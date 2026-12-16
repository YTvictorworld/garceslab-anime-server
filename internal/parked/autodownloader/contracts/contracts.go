// Package contracts is what a future auto-downloader must offer (the feature is parked, see
// ../README.md): the AutoDownloader interface and the types its routes and plugin hooks used
// (SimulationResult, Candidate, NormalizedTorrent), with the same names and JSON, so the generated
// TypeScript types (AutoDownloader_*) don't change. The rules and profiles themselves are
// anime.AutoDownloaderRule and anime.AutoDownloaderProfile (internal/modules/catalog/contracts/anime)
// and the settings stay in the app settings (models.AutoDownloaderSettings).
package contracts

import (
	"context"
	hibiketorrent "seanime/internal/modules/extensions/contracts/hibike/torrent"

	"github.com/5rahim/habari"
)

// AutoDownloader checks the torrent providers for new episodes of the anime that have a rule and
// downloads (or queues) the best torrent for each.
type AutoDownloader interface {
	// Run checks for new episodes now, if the auto-downloader is enabled.
	Run(ctx context.Context) error
	// Simulate runs a check of the given rules (all when none) without downloading anything and
	// returns what would be downloaded.
	Simulate(ctx context.Context, ruleIDs ...uint) ([]*SimulationResult, error)
}

// SimulationResult represents a torrent that would be downloaded in simulation mode
type SimulationResult struct {
	RuleID      uint   `json:"ruleId"`
	MediaID     int    `json:"mediaId"`
	Episode     int    `json:"episode"`
	Link        string `json:"link"`
	Hash        string `json:"hash"`
	TorrentName string `json:"torrentName"`
	Score       int    `json:"score"`
	ExtensionID string `json:"extensionId"`
	IsDelayed   bool   `json:"isDelayed"`
}

// Candidate represents a potential torrent to download with its score
type Candidate struct {
	Torrent *NormalizedTorrent
	Score   int
}

// NormalizedTorrent is a struct built from torrent from a provider.
// It is used to normalize the data from different providers so that it can be used by the AutoDownloader.
type NormalizedTorrent struct {
	*hibiketorrent.AnimeTorrent
	ParsedData  *habari.Metadata `json:"parsedData"`
	magnet      string           // Access using GetMagnet()
	ExtensionID string
}

// GetMagnet returns the magnet link the auto-downloader resolved for the torrent ("" when none).
func (t *NormalizedTorrent) GetMagnet() string { return t.magnet }
