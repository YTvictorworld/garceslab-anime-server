// Package contracts is what future torrent clients must offer (the feature is parked, see
// ../README.md): the TorrentClients interface and the types its routes returned, with the same
// names and JSON, so the generated TypeScript types (TorrentClient_*) don't change. Torrent is also
// a type plugins know (it is listed for the plugin hooks' definitions).
package contracts

import (
	"context"
	"time"
)

// TorrentClients sends torrents to a torrent client (qBittorrent, Transmission or the built-in
// client) and lists what it is downloading.
type TorrentClients interface {
	// ActiveTorrents lists the torrents of the client, optionally of one category, sorted by sort.
	ActiveTorrents(ctx context.Context, category *string, sort string) ([]*Torrent, error)
	// AddMagnets adds magnet links, downloading them to destination.
	AddMagnets(ctx context.Context, magnets []string, destination string) error
	// Files lists the files of a torrent the client knows.
	Files(ctx context.Context, hash string) ([]string, error)
}

const (
	TorrentStatusDownloading TorrentStatus = "downloading"
	TorrentStatusSeeding     TorrentStatus = "seeding"
	TorrentStatusPaused      TorrentStatus = "paused"
	TorrentStatusOther       TorrentStatus = "other"
	TorrentStatusStopped     TorrentStatus = "stopped"
	TorrentStatusQueued      TorrentStatus = "queued"
	TorrentStatusError       TorrentStatus = "error"
)

type (
	Torrent struct {
		Name        string        `json:"name"`
		Hash        string        `json:"hash"`
		Seeds       int           `json:"seeds"`
		UpSpeed     string        `json:"upSpeed"`
		DownSpeed   string        `json:"downSpeed"`
		Progress    float64       `json:"progress"`
		Size        string        `json:"size"`
		Eta         string        `json:"eta"`
		Status      TorrentStatus `json:"status"`
		ContentPath string        `json:"contentPath"`
		Peers       int           `json:"peers"`
		Ratio       float64       `json:"ratio"`
		AddedAt     time.Time     `json:"addedAt"`
		QueueIndex  int           `json:"queueIndex"`
		ForceStart  bool          `json:"forceStart"`
		Sequential  bool          `json:"sequential"`
		Error       string        `json:"error"`
	}
	TorrentStatus string
)
