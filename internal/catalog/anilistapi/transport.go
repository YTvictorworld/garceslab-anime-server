package anilistapi

import (
	"sync/atomic"
)

// Transport is the AniList request state shared by every AniList client of the process: the
// current request provider (official or custom API), the rate limit blocker, when the last
// "rate limited" toast was sent and whether failed requests are logged.
//
// Garceslab Anime (S-17b): this used to be package variables. The process now keeps one
// Transport, created at startup (core.NewApp) and passed to every client, so all clients
// still share one provider and one rate limit. Tests create their own.
type Transport struct {
	providers   requestProviderRegistry
	rateBlocker requestRateBlocker
	// sentRateLimitWarningAt is when the last "rate limited" warning toast was sent (Unix
	// nanoseconds, 0 = never); atomic since #195.
	sentRateLimitWarningAt atomic.Int64
	// noErrLogs mutes the "Failed Request" log while the cache layer's health check asks for
	// anime 1 (BaseAnimeByID(1)).
	noErrLogs atomic.Bool
}

// NewTransport returns a transport on the official AniList API.
func NewTransport() *Transport {
	t := &Transport{
		rateBlocker: newAniListRateBlocker(),
	}
	t.UseOfficialAPI()
	return t
}
