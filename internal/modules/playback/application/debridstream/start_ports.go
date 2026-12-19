package debridstream

// The debrid provider behind the stream start's ports (ports.go): the account's file list, the
// file choice of a release picked by hand, the link.

import (
	"context"
	"errors"
	"seanime/internal/modules/catalog/contracts/anilist"
	debrid "seanime/internal/modules/debrid/contracts"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"
	"seanime/internal/modules/playback/domain"
)

// startPorts are the ports one start uses, on its provider.
type startPorts struct {
	metadata TorrentMetadata
	files    FilePicker
	links    StreamLinkProvider
}

// startPortsFor builds them on provider; metadata is nil when the service can't list an added
// torrent's files.
func (r *Repository) startPortsFor(provider debrid.Provider) startPorts {
	ports := startPorts{
		files: manualFilePicker{repository: r},
		links: providerLinks{provider: provider},
	}
	if lister, ok := provider.(debrid.AddedTorrentFileLister); ok {
		status, _ := provider.(debrid.AddedTorrentStatusReader)
		ports.metadata = providerMetadata{lister: lister, status: status}
	}
	return ports
}

// providerMetadata reads the file list from the account (services with
// debrid.AddedTorrentFileLister, TorBox), and the download progress with it when the service
// tells it (debrid.AddedTorrentStatusReader, nil otherwise).
type providerMetadata struct {
	lister debrid.AddedTorrentFileLister
	status debrid.AddedTorrentStatusReader
}

func (m providerMetadata) AddedFiles(id string) (TorrentFiles, error) {
	if m.status != nil {
		st, err := m.status.AddedTorrentStatus(id)
		if err != nil {
			return TorrentFiles{}, err
		}
		info := st.Info
		return TorrentFiles{
			Ready: info != nil && len(info.Files) > 0,
			Info:  info,
			Progress: domain.DownloadSnapshot{
				Reported: true,
				State:    st.State,
				Done:     st.Done,
				Bytes:    st.DownloadedBytes,
				Seeders:  st.Seeders,
				Peers:    st.Peers,
				Speed:    st.DownloadSpeed,
			},
		}, nil
	}
	info, err := m.lister.AddedTorrentFiles(id)
	if err != nil {
		return TorrentFiles{}, err
	}
	return TorrentFiles{Ready: info != nil && len(info.Files) > 0, Info: info}, nil
}

// errNoAddedFileLister is a service that can't list an added torrent's files.
var errNoAddedFileLister = errors.New("the debrid service can't list the files of an added torrent")

// manualFilePicker is the choice of a release picked by hand (chooseManualFile): the only file, the
// file the user chose, or the episode's file found by analysing the list.
type manualFilePicker struct {
	repository *Repository
}

func (p manualFilePicker) PickFile(info *debrid.TorrentInfo, t *hibiketorrent.AnimeTorrent, media *anilist.CompleteAnime, episodeNumber int, fileIndex *int) (string, string, error) {
	pt, err := p.repository.chooseManualFile(info, t, media, episodeNumber, fileIndex)
	if err != nil {
		return "", "", err
	}
	return pt.fileId, pt.filepath, nil
}

// providerLinks asks the provider for the link.
type providerLinks struct {
	provider debrid.Provider
}

func (l providerLinks) StreamLink(ctx context.Context, id, fileId string, progress chan debrid.TorrentItem) (string, error) {
	return l.provider.GetTorrentStreamUrl(ctx, debrid.StreamTorrentOptions{ID: id, FileId: fileId}, progress)
}
