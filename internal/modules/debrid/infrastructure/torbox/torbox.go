package torbox

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"seanime/internal/constants"
	debrid "seanime/internal/modules/debrid/contracts"
	"seanime/internal/shared/logging"
	"seanime/internal/util"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"github.com/samber/mo"
)

type (
	TorBox struct {
		baseUrl string
		apiKey  mo.Option[string]
		client  *http.Client
		logger  *zerolog.Logger

		// Garceslab Anime: file lists of cached torrents per info hash (file_list.go).
		fileListsOnce  sync.Once
		fileListsCache *fileListCache
	}

	Response struct {
		Success bool        `json:"success"`
		Detail  string      `json:"detail"`
		Data    interface{} `json:"data"`
	}

	File struct {
		ID        int    `json:"id"`
		MD5       string `json:"md5"`
		S3Path    string `json:"s3_path"`
		Name      string `json:"name"`
		Size      int    `json:"size"`
		MimeType  string `json:"mimetype"`
		ShortName string `json:"short_name"`
	}

	Torrent struct {
		ID               int     `json:"id"`
		Hash             string  `json:"hash"`
		CreatedAt        string  `json:"created_at"`
		UpdatedAt        string  `json:"updated_at"`
		Magnet           string  `json:"magnet"`
		Size             int64   `json:"size"`
		Active           bool    `json:"active"`
		AuthID           string  `json:"auth_id"`
		DownloadState    string  `json:"download_state"`
		Seeds            int     `json:"seeds"`
		Peers            int     `json:"peers"`
		Ratio            float64 `json:"ratio"`
		Progress         float64 `json:"progress"`
		DownloadSpeed    float64 `json:"download_speed"`
		UploadSpeed      float64 `json:"upload_speed"`
		Name             string  `json:"name"`
		ETA              int64   `json:"eta"`
		Server           float64 `json:"server"`
		TorrentFile      bool    `json:"torrent_file"`
		ExpiresAt        string  `json:"expires_at"`
		DownloadPresent  bool    `json:"download_present"`
		DownloadFinished bool    `json:"download_finished"`
		Files            []*File `json:"files"`
		InactiveCheck    int     `json:"inactive_check"`
		Availability     float64 `json:"availability"`
	}

	TorrentInfo struct {
		Name  string             `json:"name"`
		Hash  string             `json:"hash"`
		Size  int64              `json:"size"`
		Files []*TorrentInfoFile `json:"files"`
	}

	TorrentInfoFile struct {
		Name string `json:"name"` // e.g. "Big Buck Bunny/Big Buck Bunny.mp4"
		Size int64  `json:"size"`
	}

	InstantAvailabilityItem struct {
		Name  string `json:"name"`
		Hash  string `json:"hash"`
		Size  int64  `json:"size"`
		Files []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"files"`
	}
)

func NewTorBox(logger *zerolog.Logger) debrid.Provider {
	return &TorBox{
		baseUrl: "https://api.torbox.app/v1/api",
		apiKey:  mo.None[string](),
		client: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        10,
				MaxIdleConnsPerHost: 5,
				IdleConnTimeout:     90 * time.Second,
			},
		},
		logger:         logger,
		fileListsCache: newFileListCache(),
	}
}

func (t *TorBox) GetSettings() debrid.Settings {
	return debrid.Settings{
		ID:   "torbox",
		Name: "TorBox",
	}
}

func (t *TorBox) doQuery(method, uri string, body io.Reader, contentType string) (*Response, error) {
	return t.doQueryCtx(context.Background(), method, uri, body, contentType)
}

func (t *TorBox) doQueryCtx(ctx context.Context, method, uri string, body io.Reader, contentType string) (*Response, error) {
	apiKey, found := t.apiKey.Get()
	if !found {
		return nil, debrid.ErrNotAuthenticated
	}

	// Garceslab Anime (#272): uri can carry the API token (requestdl?token=…), and Go's HTTP
	// client puts the whole URL in its errors. They leave here without it (cleanErr).
	req, err := http.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return nil, cleanErr(err)
	}
	req.Header.Add("Content-Type", contentType)
	req.Header.Add("Authorization", "Bearer "+apiKey)
	req.Header.Add("User-Agent", "Seanime/"+constants.Version)

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, cleanErr(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests { // Garceslab Anime
		return nil, fmt.Errorf("request failed: code %d: %w", resp.StatusCode, debrid.ErrRateLimited)
	}
	if resp.StatusCode >= 400 {
		bodyB, _ := io.ReadAll(resp.Body)
		// Garceslab Anime: typed, so callers can tell a 404 apart (same message as before).
		return nil, &statusError{code: resp.StatusCode, body: string(bodyB)}
	}

	bodyB, err := io.ReadAll(resp.Body)
	if err != nil {
		t.logger.Error().Err(logging.RedactServiceError(err)).Msg("debrid: Failed to read response body")
		return nil, err
	}

	var ret Response
	if err := json.Unmarshal(bodyB, &ret); err != nil {
		trimmedBody := string(bodyB)
		if len(trimmedBody) > 2000 {
			trimmedBody = trimmedBody[:2000] + "..."
		}
		// Garceslab Anime (#272): a requestdl answer holds the download link and its token.
		t.logger.Error().Err(debrid.ErrUnexpectedAnswer).Msg("debrid: Failed to decode response, response body: " + logging.RedactServiceText(trimmedBody))
		return nil, debrid.ErrUnexpectedAnswer
	}

	if !ret.Success {
		// Garceslab Anime (#151): typed (same message as before), so the swarm lookup can tell
		// TorBox's own "couldn't read the metadata" answer from an outage.
		return nil, &apiFailure{detail: ret.Detail}
	}

	return &ret, nil
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

func (t *TorBox) Authenticate(apiKey string) error {
	t.apiKey = mo.Some(apiKey)
	return nil
}

func (t *TorBox) GetInstantAvailability(hashes []string) map[string]debrid.TorrentItemInstantAvailability {

	t.logger.Trace().Strs("hashes", hashes).Msg("debrid: Checking instant availability")

	availability := make(map[string]debrid.TorrentItemInstantAvailability)

	if len(hashes) == 0 {
		return availability
	}

	// Garceslab Anime: one batched checkcached call with file lists (file_list.go). The file
	// lists are kept, so GetTorrentInfo answers the auto-select candidates from memory. The
	// result is keyed by the hash as the caller gave it (TorBox may answer in another case).
	cached, err := t.checkCachedFiles(context.Background(), hashes)
	if err != nil {
		t.logger.Debug().Str("error", err.Error()).Msg("debrid: Cache check failed for some hashes")
	}

	for hash, info := range cached {
		item := debrid.TorrentItemInstantAvailability{
			CachedFiles: make(map[string]*debrid.CachedFile),
		}
		for idx, file := range info.Files {
			item.CachedFiles[strconv.Itoa(idx)] = &debrid.CachedFile{
				Name: strings.TrimPrefix(file.Path, "/"), // the name as TorBox lists it
				Size: file.Size,
			}
		}
		availability[hash] = item
	}

	return availability
}

func (t *TorBox) AddTorrent(opts debrid.AddTorrentOptions) (string, error) {

	// Check if the torrent is already added by checking existing torrents
	if opts.InfoHash != "" {
		// First check if it's already in our account using a more efficient approach
		torrents, err := t.getTorrents()
		if err == nil {
			for _, torrent := range torrents {
				if strings.EqualFold(torrent.Hash, opts.InfoHash) {
					return strconv.Itoa(torrent.ID), nil
				}
			}
		}
		// Small delay to avoid rate limiting
		time.Sleep(500 * time.Millisecond)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	t.logger.Trace().Str("magnetLink", logging.RedactMagnet(opts.MagnetLink)).Msg("debrid: Adding torrent")

	err := writer.WriteField("magnet", opts.MagnetLink)
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to add torrent: %w", err)
	}

	//err = writer.WriteField("seed", "1")
	//if err != nil {
	//	return "", fmt.Errorf("debrid: Failed to add torrent: %w", err)
	//}

	err = writer.Close()
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to add torrent: %w", err)
	}

	resp, err := t.doQuery("POST", t.baseUrl+"/torrents/createtorrent", &body, writer.FormDataContentType())
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to add torrent: %w", err)
	}

	type data struct {
		ID   int    `json:"torrent_id"`
		Name string `json:"name"`
		Hash string `json:"hash"`
	}

	marshaledData, _ := json.Marshal(resp.Data)

	var d data
	err = json.Unmarshal(marshaledData, &d)
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to add torrent: %w", debrid.ErrUnexpectedAnswer)
	}

	t.logger.Debug().Str("torrentId", strconv.Itoa(d.ID)).Str("torrentName", d.Name).Str("torrentHash", d.Hash).Msg("debrid: Torrent added")

	return strconv.Itoa(d.ID), nil
}

// GetTorrentStreamUrl blocks until the torrent is downloaded and returns the stream URL for the torrent file by calling GetTorrentDownloadUrl.
func (t *TorBox) GetTorrentStreamUrl(ctx context.Context, opts debrid.StreamTorrentOptions, itemCh chan debrid.TorrentItem) (streamUrl string, err error) {

	t.logger.Trace().Str("torrentId", opts.ID).Str("fileId", opts.FileId).Msg("debrid: Retrieving stream link")

	doneCh := make(chan struct{})

	go func(ctx context.Context) {
		defer func() {
			close(doneCh)
		}()

		var errRetries int

		checkTorrentReady := func() (string, bool, bool, error) {
			// Garceslab Anime: keep the raw torrent so the download link step reuses its file
			// list instead of fetching the torrent again (one TorBox call less per stream).
			raw, _err := t.getTorrent(opts.ID)
			var torrent *debrid.TorrentItem
			if _err == nil {
				torrent = toDebridTorrent(raw)
			}
			if _err != nil {
				errRetries++
				if errRetries >= 5 {
					return "", false, false, fmt.Errorf("debrid: Failed to get torrent: %w", _err)
				}
				t.logger.Warn().Err(logging.RedactServiceError(_err)).Msg("debrid: Failed to get torrent status, retrying...")
				return "", false, false, nil
			}
			errRetries = 0

			select {
			case itemCh <- *torrent:
			default:
			}

			if torrent.IsReady {
				downloadUrl, dErr := t.downloadUrl(debrid.DownloadTorrentOptions{
					ID:     opts.ID,
					FileId: opts.FileId,
				}, raw)
				if dErr != nil {
					t.logger.Warn().Err(logging.RedactServiceError(dErr)).Msg("debrid: Failed to get download URL, retrying...")
					return "", true, false, nil
				}

				return downloadUrl, true, true, nil
			}

			return "", false, false, nil
		}

		sUrl, _, ok, checkErr := checkTorrentReady()
		if checkErr != nil {
			err = checkErr
			return
		}
		if ok {
			streamUrl = sUrl
			return
		}

		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				err = ctx.Err()
				return
			case <-ticker.C:
				sUrl, _, ok, checkErr = checkTorrentReady()
				if checkErr != nil {
					err = checkErr
					return
				}
				if ok {
					streamUrl = sUrl
					return
				}
			}
		}
	}(ctx)

	<-doneCh

	return
}

func (t *TorBox) GetTorrentDownloadUrl(opts debrid.DownloadTorrentOptions) (downloadUrl string, err error) {
	return t.downloadUrl(opts, nil)
}

// downloadUrl is GetTorrentDownloadUrl; known, when not nil, is the torrent just fetched by the
// caller (Garceslab Anime: saves a second /mylist call).
func (t *TorBox) downloadUrl(opts debrid.DownloadTorrentOptions, known *Torrent) (downloadUrl string, err error) {

	t.logger.Trace().Str("torrentId", opts.ID).Msg("debrid: Retrieving download link")

	apiKey, found := t.apiKey.Get()
	if !found {
		return "", fmt.Errorf("debrid: Failed to get download URL: %w", debrid.ErrNotAuthenticated)
	}

	requestUrl := t.baseUrl + fmt.Sprintf("/torrents/requestdl?token=%s&torrent_id=%s&zip_link=true&append_name=true", apiKey, opts.ID)
	if opts.FileId != "" {
		// Get the actual file ID
		torrent := known
		if torrent == nil || len(torrent.Files) == 0 {
			torrent, err = t.getTorrent(opts.ID)
			if err != nil {
				return "", fmt.Errorf("debrid: Failed to get download URL: %w", err)
			}
		}
		// Garceslab Anime: by path (then name and size), not only the short name (file_list.go).
		f := t.matchFile(torrent, opts.FileId)
		if f == nil {
			return "", fmt.Errorf("debrid: Failed to get download URL, file not found")
		}
		fId := strconv.Itoa(f.ID)
		requestUrl = t.baseUrl + fmt.Sprintf("/torrents/requestdl?token=%s&torrent_id=%s&file_id=%s&append_name=true", apiKey, opts.ID, fId)
	}

	resp, err := t.doQuery("GET", requestUrl, nil, "application/json")
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to get download URL: %w", err)
	}

	marshaledData, _ := json.Marshal(resp.Data)

	var d string
	err = json.Unmarshal(marshaledData, &d)
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to get download URL: %w", debrid.ErrUnexpectedAnswer)
	}
	d, err = normalizeDownloadUrl(d)
	if err != nil {
		return "", fmt.Errorf("debrid: Failed to get download URL: %w", err)
	}

	t.logger.Debug().Msg("debrid: Download link retrieved") // Garceslab Anime: never log the link (it carries the token)

	return d, nil
}

// errBadDownloadLink is a download link TorBox sent that isn't a valid URL. It never holds the
// link: the link carries the API token (#272).
var errBadDownloadLink = errors.New("the service sent a download link that isn't a valid URL")

func normalizeDownloadUrl(downloadUrl string) (string, error) {
	downloadUrl = encodeFilename(downloadUrl)

	parsedUrl, err := url.Parse(downloadUrl)
	if err != nil {
		// Garceslab Anime (#272): url.Parse's error holds the whole link (and its token).
		return "", errBadDownloadLink
	}

	return parsedUrl.String(), nil
}

func encodeFilename(downloadUrl string) string {
	key := "&filename="
	idx := strings.LastIndex(downloadUrl, key)
	if idx == -1 {
		key = "?filename="
		idx = strings.LastIndex(downloadUrl, key)
	}
	if idx == -1 {
		return downloadUrl
	}

	start := idx + len(key)
	filename := downloadUrl[start:]

	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(filename))

	for i := 0; i < len(filename); i++ {
		c := filename[i]
		if c == '%' && i+2 < len(filename) && isHex(filename[i+1]) && isHex(filename[i+2]) {
			b.WriteString(filename[i : i+3])
			i += 2
			continue
		}
		if c >= 'a' && c <= 'z' ||
			c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}

	return downloadUrl[:start] + b.String()
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' ||
		c >= 'a' && c <= 'f' ||
		c >= 'A' && c <= 'F'
}

func (t *TorBox) GetTorrent(id string) (ret *debrid.TorrentItem, err error) {
	torrent, err := t.getTorrent(id)
	if err != nil {
		return nil, err
	}

	ret = toDebridTorrent(torrent)

	return ret, nil
}

func (t *TorBox) getTorrent(id string) (ret *Torrent, err error) {

	resp, err := t.doQuery("GET", t.baseUrl+fmt.Sprintf("/torrents/mylist?bypass_cache=true&id=%s", id), nil, "application/json")
	if err != nil {
		return nil, fmt.Errorf("debrid: Failed to get torrent: %w", err)
	}

	marshaledData, _ := json.Marshal(resp.Data)

	err = json.Unmarshal(marshaledData, &ret)
	if err != nil {
		return nil, fmt.Errorf("debrid: Failed to parse torrent: %w", debrid.ErrUnexpectedAnswer)
	}

	return ret, nil
}

// GetTorrentInfo uses the info hash to return the torrent's data.
//
// Garceslab Anime (issue #43): the file list comes from TorBox's cache whenever it has the
// torrent: from memory when the instant-availability check (or an earlier call) already listed
// it, else from one checkcached call. Only a hash TorBox has no cache for falls back to
// /torrentinfo, which reads the swarm, with a short timeout (file_list.go).
func (t *TorBox) GetTorrentInfo(opts debrid.GetTorrentInfoOptions) (ret *debrid.TorrentInfo, err error) {

	if opts.InfoHash == "" {
		return nil, fmt.Errorf("debrid: No info hash provided")
	}

	cache := t.fileLists()
	info, known := cache.get(opts.InfoHash)
	var cErr error
	if !known {
		var found map[string]*debrid.TorrentInfo
		found, cErr = t.checkCachedFiles(context.Background(), []string{opts.InfoHash})
		if cErr != nil {
			t.logger.Debug().Str("error", cErr.Error()).Msg("debrid: Cache check failed, trying torrent info")
		}
		info = found[opts.InfoHash]
	}
	if info != nil && len(info.Files) > 0 {
		return info, nil
	}

	// Garceslab Anime (#151): an invalid key fails the cache check too; it isn't a release
	// that isn't ready, so don't fall back to the swarm (it would fail the same way).
	if !known && isAuthFailure(cErr) {
		return nil, authFailure(cErr)
	}

	// Not cached (or listed without files): ask the swarm, briefly.
	t.logger.Debug().Str("hash", opts.InfoHash).Msg("debrid: Torrent not in the service's cache, reading its metadata from the swarm")
	ret, err = t.torrentInfoFromSwarm(context.Background(), opts.InfoHash)
	if err != nil {
		return nil, swarmUnavailable(err)
	}
	if len(ret.Files) == 0 {
		// Garceslab Anime: no file list yet (e.g. only the trackers were found); the stream
		// start adds the torrent and reads the list from the account (debrid/pending_files.go).
		return nil, fmt.Errorf("debrid: no file list for the torrent yet: %w", debrid.ErrFileListUnavailable)
	}
	cache.put(opts.InfoHash, ret)
	return ret, nil
}

func (t *TorBox) GetTorrents() (ret []*debrid.TorrentItem, err error) {

	torrents, err := t.getTorrents()
	if err != nil {
		return nil, fmt.Errorf("debrid: Failed to get torrents: %w", err)
	}

	// Limit the number of torrents to 500
	if len(torrents) > 500 {
		torrents = torrents[:500]
	}

	for _, t := range torrents {
		ret = append(ret, toDebridTorrent(t))
	}

	slices.SortFunc(ret, func(i, j *debrid.TorrentItem) int {
		return cmp.Compare(j.AddedAt, i.AddedAt)
	})

	return ret, nil
}

func (t *TorBox) getTorrents() (ret []*Torrent, err error) {

	resp, err := t.doQuery("GET", t.baseUrl+"/torrents/mylist?bypass_cache=true", nil, "application/json")
	if err != nil {
		return nil, fmt.Errorf("debrid: Failed to get torrents: %w", err)
	}

	marshaledData, _ := json.Marshal(resp.Data)

	err = json.Unmarshal(marshaledData, &ret)
	if err != nil {
		t.logger.Error().Err(debrid.ErrUnexpectedAnswer).Msg("debrid: Failed to parse torrents")
		return nil, fmt.Errorf("debrid: Failed to parse torrents: %w", debrid.ErrUnexpectedAnswer)
	}

	return ret, nil
}

func toDebridTorrent(t *Torrent) (ret *debrid.TorrentItem) {

	addedAt, _ := time.Parse(time.RFC3339Nano, t.CreatedAt)

	completionPercentage := int(t.Progress * 100)

	ret = &debrid.TorrentItem{
		ID:                   strconv.Itoa(t.ID),
		Name:                 t.Name,
		Hash:                 t.Hash,
		Size:                 t.Size,
		FormattedSize:        util.Bytes(uint64(t.Size)),
		CompletionPercentage: completionPercentage,
		ETA:                  util.FormatETA(int(t.ETA)),
		Status:               toDebridTorrentStatus(t),
		AddedAt:              addedAt.Format(time.RFC3339),
		Speed:                util.ToHumanReadableSpeed(int(t.DownloadSpeed)),
		Seeders:              t.Seeds,
		IsReady:              t.DownloadPresent,
	}

	return
}

func toDebridTorrentInfo(t *TorrentInfo) (ret *debrid.TorrentInfo) {

	var files []*debrid.TorrentItemFile
	for idx, f := range t.Files {
		nameParts := strings.Split(f.Name, "/")
		var name string

		if len(nameParts) == 1 {
			name = nameParts[0]
		} else {
			name = nameParts[len(nameParts)-1]
		}

		files = append(files, &debrid.TorrentItemFile{
			// Garceslab Anime: the file's path in the torrent, not its base name, so files with
			// the same name in different folders ("S1/01.mkv", "S2/01.mkv") stay distinct.
			// GetTorrentDownloadUrl and CachedFileLink map it to TorBox's file id by path (and
			// size), never by position (matchFile in file_list.go).
			ID:    f.Name,
			Index: idx,
			Name:  name,                       // e.g. "Big Buck Bunny.mp4"
			Path:  fmt.Sprintf("/%s", f.Name), // e.g. "/Big Buck Bunny/Big Buck Bunny.mp4"
			Size:  f.Size,
		})
	}

	ret = &debrid.TorrentInfo{
		Name:  t.Name,
		Hash:  t.Hash,
		Size:  t.Size,
		Files: files,
	}

	return
}

func toDebridTorrentStatus(t *Torrent) debrid.TorrentItemStatus {
	if t.DownloadFinished && t.DownloadPresent {
		switch t.DownloadState {
		case "uploading":
			return debrid.TorrentItemStatusSeeding
		default:
			return debrid.TorrentItemStatusCompleted
		}
	}

	switch t.DownloadState {
	case "downloading", "metaDL":
		return debrid.TorrentItemStatusDownloading
	case "stalled", "stalled (no seeds)":
		return debrid.TorrentItemStatusStalled
	case "completed", "cached":
		return debrid.TorrentItemStatusCompleted
	case "paused":
		return debrid.TorrentItemStatusPaused
	default:
		return debrid.TorrentItemStatusOther
	}
}

func (t *TorBox) DeleteTorrent(id string) error {

	type body = struct {
		ID        int    `json:"torrent_id"`
		Operation string `json:"operation"`
	}

	b := body{
		ID:        util.StringToIntMust(id),
		Operation: "delete",
	}

	marshaledData, _ := json.Marshal(b)

	_, err := t.doQuery("POST", t.baseUrl+fmt.Sprintf("/torrents/controltorrent"), bytes.NewReader(marshaledData), "application/json")
	if err != nil {
		return fmt.Errorf("debrid: Failed to delete torrent: %w", err)
	}

	return nil
}
