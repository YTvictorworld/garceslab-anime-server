package debrid

// Garceslab Anime: releases the debrid service has no cache for and whose file list it can't
// read before they are added.
//
// To pick the episode file of a torrent, the stream start needs its file list. For a torrent
// the service has cached, it is known at once. For one it hasn't, TorBox can only read it from
// the BitTorrent network (DHT), and for a fresh release with few peers that often takes longer
// than the short lookup allows, or never finishes without the torrent being downloaded. Such a
// release can still be played: it is added to the account (the service downloads it anyway
// before it can be streamed) and its file list is read from the account once the service has
// fetched the torrent's metadata.

import "errors"

// ErrFileListUnavailable is returned (wrapped) by GetTorrentInfo when the service couldn't read
// the file list of a torrent it has no cache for, without the torrent being in the account.
var ErrFileListUnavailable = errors.New("the debrid service couldn't read the torrent's file list before adding it")

// AddedTorrentFileLister is implemented by services that can list the files of a torrent that
// is in the account, as soon as they have its metadata (TorBox).
type AddedTorrentFileLister interface {
	// AddedTorrentFiles returns the files of the account's torrent id, with the same file IDs
	// as GetTorrentInfo, or an empty list while the service is still fetching the metadata.
	AddedTorrentFiles(id string) (*TorrentInfo, error)
}

// AddedTorrentStatusReader is implemented by services that, besides the files, tell how the
// download of a torrent in the account is going (TorBox). The stream start then gives up on a
// download that stopped making progress instead of waiting for the whole limit.
type AddedTorrentStatusReader interface {
	// AddedTorrentStatus reads the account's torrent id once: its files, as AddedTorrentFiles
	// returns them, and its download progress.
	AddedTorrentStatus(id string) (*AddedTorrentStatus, error)
}

// AddedTorrentStatus is one read of a torrent in the account.
type AddedTorrentStatus struct {
	// Info has the torrent's files (empty while the service is still fetching the metadata).
	Info *TorrentInfo
	// State is the service's own word for the download ("metaDL", "downloading"…).
	State string
	// Done is the downloaded fraction, 0 to 1.
	Done float64
	// DownloadedBytes is how much is downloaded (0 when the service doesn't tell).
	DownloadedBytes int64
	// Seeders is how many seeders the service sees.
	Seeders int
	// Peers is how many peers the service is connected to.
	Peers int
	// DownloadSpeed is in bytes per second.
	DownloadSpeed int64
}
