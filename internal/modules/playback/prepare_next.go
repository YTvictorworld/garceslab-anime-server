package playback

// Garceslab Anime: wiring of "prepare the next episode" (#76, application/preparenext) on the
// debrid stream start, and the release choice ahead that internal/host lends to the subtitle
// translation's airing queue.

import (
	"context"
	"errors"
	"os"
	"strings"

	library "seanime/internal/modules/library/contracts"
	"seanime/internal/modules/playback/application/debridstream"
	"seanime/internal/modules/playback/application/preparenext"
	playback "seanime/internal/modules/playback/contracts"
	profiles "seanime/internal/modules/profiles/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"seanime/internal/shared/eventbus"
)

// PrepareNextEnvVar turns "prepare the next episode" off for the whole server ("0" or "false").
const PrepareNextEnvVar = "SEANIME_PREPARE_NEXT_EPISODE"

// prepareNextDisabled reads PrepareNextEnvVar (default on).
func prepareNextDisabled(getenv func(string) string) bool {
	if getenv == nil {
		getenv = os.Getenv
	}
	v := strings.TrimSpace(getenv(PrepareNextEnvVar))
	return v == "0" || strings.EqualFold(v, "false") || strings.EqualFold(v, "off")
}

// newPrepareNext builds the use case on the module's debrid stream start and lets the start use
// its choices.
func newPrepareNext(m *Module, deps Deps) *preparenext.Service {
	repo := m.debridClient
	var publish preparenext.Publisher
	if deps.Bus != nil {
		topic := eventbus.NewTopic[playback.NextEpisodeEvent](playback.NextEpisodePreparedTopic)
		publish = func(ev playback.NextEpisodeEvent) { eventbus.Publish(deps.Bus, topic, ev) }
	}
	svc := preparenext.New(preparenext.Deps{
		Finder:   prepareFinder{repo: repo},
		Adder:    prepareAdder{repo: repo},
		Catalog:  prepareCatalog{repo: repo},
		Settings: prepareSettings{m: m},
		Publish:  publish,
		Logger:   deps.Logger,
		Disabled: prepareNextDisabled(deps.Getenv),
	})
	repo.SetPreparedReleases(preparedReleases{svc: svc})
	return svc
}

// startPrepareNext subscribes to the episode progress (nothing without a bus).
func (m *Module) startPrepareNext() error {
	if m.deps.Bus == nil || m.prepareNext == nil || m.progressSub != nil {
		return nil
	}
	sub, err := eventbus.Subscribe(m.deps.Bus, eventbus.NewTopic[library.EpisodeProgressEvent](library.EpisodeProgressTopic),
		eventbus.Options{Name: "playback.prepare-next", Buffer: 64})
	if err != nil {
		return err
	}
	m.progressSub = sub
	m.progressDone = make(chan struct{})
	go func() {
		defer close(m.progressDone)
		for ev := range sub.C() {
			m.prepareNext.OnProgress(ev)
		}
	}()
	return nil
}

// stopPrepareNext ends the subscription and the searches in flight.
func (m *Module) stopPrepareNext() {
	if m.progressSub != nil {
		m.progressSub.Unsubscribe()
		<-m.progressDone
		m.progressSub = nil
	}
	if m.prepareNext != nil {
		m.prepareNext.Close()
	}
}

type prepareFinder struct{ repo *debridstream.Repository }

func (f prepareFinder) PickRelease(ctx context.Context, mediaID, episode int) (preparenext.Pick, error) {
	p, err := f.repo.PickRelease(ctx, mediaID, episode)
	if err != nil || !p.Found {
		return preparenext.Pick{}, err
	}
	return preparenext.Pick{Found: true, Cached: p.Cached, ProviderID: p.ProviderID, InfoHash: p.InfoHash,
		FileID: p.FileID, FilePath: p.FilePath, Release: p.Release}, nil
}

type prepareAdder struct{ repo *debridstream.Repository }

func (a prepareAdder) AddRelease(ctx context.Context, pick preparenext.Pick) error {
	rel, ok := pick.Release.(*debridstream.PreparedRelease)
	if !ok {
		return errors.New("no prepared release")
	}
	return a.repo.AddRelease(ctx, rel)
}

type prepareCatalog struct{ repo *debridstream.Repository }

func (c prepareCatalog) NextEpisode(ctx context.Context, mediaID, _ int) (int, int, error) {
	return c.repo.NextEpisodeInfo(ctx, mediaID)
}

type prepareSettings struct{ m *Module }

func (s prepareSettings) Enabled(ctx context.Context, profileID int64) bool {
	if f := s.m.prepareEnabled.Load(); f != nil {
		return (*f)(ctx, profileID)
	}
	return true
}

func (s prepareSettings) Key(ctx context.Context) string { return s.m.debridClient.SelectionKey(ctx) }

type preparedReleases struct{ svc *preparenext.Service }

func (p preparedReleases) TakeRelease(ctx context.Context, mediaID, episode int) (*debridstream.PreparedRelease, bool) {
	pick, ok := p.svc.Take(ctx, mediaID, episode)
	if !ok {
		return nil, false
	}
	rel, ok := pick.Release.(*debridstream.PreparedRelease)
	return rel, ok && rel != nil
}

// ReleaseChoice is a release chosen ahead for an episode (PickRelease).
type ReleaseChoice struct {
	Found      bool
	Cached     bool
	ProviderID string
	InfoHash   string
	FileID     string
	FilePath   string
}

// PickRelease runs the auto-select of mediaID's episode for a profile without starting a stream
// (nothing is added to the debrid service or shown on a device). internal/host lends it to the
// subtitle translation's airing queue.
func (m *Module) PickRelease(ctx context.Context, profileID int64, mediaID, episode int) (ReleaseChoice, error) {
	if profiles.IDFromContext(ctx) != profileID {
		ctx = profiles.WithProfile(ctx, &profiles.Profile{ID: profileID})
	}
	p, err := m.debridClient.PickRelease(ctx, mediaID, episode)
	if err != nil || !p.Found {
		return ReleaseChoice{}, err
	}
	return ReleaseChoice{Found: true, Cached: p.Cached, ProviderID: p.ProviderID, InfoHash: p.InfoHash, FileID: p.FileID, FilePath: p.FilePath}, nil
}

// TrackProbeCache is the track probe cache of the debrid streams' subtitle-aware auto-select (nil
// without the releases module); the subtitle translation reads the same cache.
func (m *Module) TrackProbeCache() releases.TrackProbeCache { return m.debridClient.TrackProbeCache() }
