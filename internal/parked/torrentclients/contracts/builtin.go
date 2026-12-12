package contracts

import "time"

// The built-in torrent client (internal/torrent_clients/builtin_client before it was parked)
// answered GET /torrent-client/details with TorrentDetails. Its @returns there reads
// "seanime.TorrentDetails", a name codegen never resolved (the package was builtin_client), so the
// generated TypeScript only knows "TorrentDetails"; the webapi keeps that line as it was so the
// generated types don't change. These are the old types, with the same JSON.

type TorrentSnapshot struct {
	Name        string    `json:"name"`
	Hash        string    `json:"hash"`
	Destination string    `json:"destination"`
	Paused      bool      `json:"paused"`
	Queued      bool      `json:"queued"`
	ForceStart  bool      `json:"forceStart"`
	Sequential  bool      `json:"sequential"`
	QueueIndex  int       `json:"queueIndex"`
	Length      int64     `json:"length"`
	Completed   int64     `json:"completed"`
	DownSpeed   int64     `json:"downSpeed"`
	UpSpeed     int64     `json:"upSpeed"`
	Seeds       int       `json:"seeds"`
	Peers       int       `json:"peers"`
	Downloaded  int64     `json:"downloaded"`
	Uploaded    int64     `json:"uploaded"`
	AddedAt     time.Time `json:"addedAt"`
	Error       string    `json:"error"`
}

type TorrentDetails struct {
	Torrent  TorrentSnapshot `json:"torrent"`
	Files    []FileDetails   `json:"files"`
	Trackers []string        `json:"trackers"`
	Peers    []PeerDetails   `json:"peers"`
}

type FileDetails struct {
	Index     int     `json:"index"`
	Path      string  `json:"path"`
	Length    int64   `json:"length"`
	Completed int64   `json:"completed"`
	Progress  float64 `json:"progress"`
	Priority  int     `json:"priority"`
}

type PeerDetails struct {
	Address string `json:"address"`
	Client  string `json:"client"`
}
