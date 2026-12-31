package debridstream

// Garceslab Anime: subtitle-aware auto-select for debrid streams (see
// internal/modules/releases/application/autoselect/track_select.go for the selection rule).

import (
	"context"
	"os"
	"seanime/internal/modules/catalog/contracts/anime"
	debrid "seanime/internal/modules/debrid/contracts"
	releases "seanime/internal/modules/releases/contracts"
	"strconv"
	"strings"
)

// ProbeTopEnvVar sets how many cached candidates may have their MKV header
// read (default 4; 0 turns the subtitle-aware step off).
const ProbeTopEnvVar = "SEANIME_AUTOSELECT_PROBE_TOP"

// SetTrackPreference sets the profiles-hook that returns the player language settings of the
// profile in ctx: preferred subtitle and audio languages (shared by the TV and the web, #393) and
// the TV's subtitle labels to ignore (comma-separated, as the TV stores them); ok is false when the profile has none of its own.
// It was the package variable TrackPreferenceCtxHook until the playback module (S-15 (b)).
func (r *Repository) SetTrackPreference(f TrackPreferenceFunc) {
	if f == nil {
		r.trackPreferenceFunc.Store(nil)
		return
	}
	r.trackPreferenceFunc.Store(&f)
}

// SetStreamResolution sets the profiles-hook that returns the preferred stream resolution of the
// profile in ctx (#101). nil: the server's value for everyone.
func (r *Repository) SetStreamResolution(f StreamResolutionFunc) {
	if f == nil {
		r.streamResolutionFunc.Store(nil)
		return
	}
	r.streamResolutionFunc.Store(&f)
}

// preferredResolution is the stream resolution for a start of the profile in ctx: the profile's
// own (#101), else the server's ("" = the highest).
func (r *Repository) preferredResolution(ctx context.Context) string {
	if hook := r.streamResolutionFunc.Load(); hook != nil {
		if v, ok := (*hook)(ctx); ok {
			return v
		}
	}
	if st := r.sett(); st != nil {
		return st.StreamPreferredResolution
	}
	return ""
}

// probeTopN reads ProbeTopEnvVar.
func probeTopN() int {
	v := strings.TrimSpace(os.Getenv(ProbeTopEnvVar))
	if v == "" {
		return releases.DefaultProbeTopN
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return releases.DefaultProbeTopN
	}
	if n > 10 {
		n = 10
	}
	return n
}

// trackPreference is the requesting profile's preference: its player language
// settings, else the auto-select profile's preferred languages (as subtitle
// languages, Japanese left out).
func (r *Repository) trackPreference(ctx context.Context, profile *anime.AutoSelectProfile) releases.TrackPreference {
	if hook := r.trackPreferenceFunc.Load(); hook != nil {
		if subs, audio, ignored, ok := (*hook)(ctx); ok {
			p := r.releases.NewTrackPreference(subs, audio, ignored)
			if !p.IsEmpty() {
				return p
			}
		}
	}
	if profile == nil {
		return releases.TrackPreference{}
	}
	var subs []string
	for _, l := range r.releases.ParseLanguages(strings.Join(profile.PreferredLanguages, ",")) {
		if l != "ja" {
			subs = append(subs, l)
		}
	}
	return releases.TrackPreference{
		Subtitles:     subs,
		IgnoredLabels: []string{"signs", "songs"},
	}
}

// trackProbeOptions returns the subtitle-aware options for this provider, or
// nil when it's off or the provider can't hand out links to cached files.
// Without a language preference only the "same work?" check uses them.
func (r *Repository) trackProbeOptions(ctx context.Context, provider debrid.Provider, profile *anime.AutoSelectProfile, onProgress func(string)) *releases.TrackProbeOptions {
	topN := probeTopN()
	if topN == 0 {
		return nil
	}
	linker, ok := provider.(debrid.CachedFileLinker)
	if !ok {
		return nil
	}
	pref := r.trackPreference(ctx, profile)
	if pref.IsEmpty() {
		// Garceslab Anime: no language to look for, but the "same work?" check still reads the
		// pick's length (autoselect/identity.go), so the options are returned anyway.
		r.logger.Debug().Msg("debridstream: No subtitle or dub language preference, not checking subtitle tracks")
	}
	o := &releases.TrackProbeOptions{
		Preference: pref,
		Linker:     linker,
		ProviderID: provider.GetSettings().ID,
		Cache:      r.trackProbeCache,
		TopN:       topN,
		OnProgress: onProgress,
		// #54: the profile's "When my subtitle language is only in a release
		// that isn't ready yet" (default: start instantly).
		WaitForLanguage: profile.WaitsForLanguage(),
	}
	// #100 (plan §6): the candidates are ranked by how they play on the starting device.
	rankForDevice(ctx, o)
	return o
}
