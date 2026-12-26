package playbacksessions

import (
	"context"
	"errors"
	"sync"

	"seanime/internal/modules/playback/application/playbacksession"
	"seanime/internal/modules/playback/domain"
	"seanime/internal/modules/playback/infrastructure/transcoder/cassette"
)

// Transcoder is the playback sessions' converter: a cassette of their own, made on first use.
type Transcoder struct {
	// Cassette returns the converter (an error: it can't run on this server).
	Cassette func() (*cassette.Cassette, error)
	// Encoder converts the video of a converted ("full") decision; BeforeProcess runs before
	// each of its ffmpeg (the budget's video memory check).
	Encoder       cassette.VideoEncoder
	BeforeProcess func(ctx context.Context) error

	mu      sync.Mutex
	sources map[string]cassette.Source
}

func (t *Transcoder) get(key string) (*cassette.Cassette, cassette.Source, error) {
	t.mu.Lock()
	src, ok := t.sources[key]
	t.mu.Unlock()
	if !ok {
		return nil, cassette.Source{}, playbacksession.ErrSessionEnded
	}
	c, err := t.Cassette()
	if err != nil {
		return nil, cassette.Source{}, err
	}
	return c, src, nil
}

// client is the name the converter's client tracker knows the session by.
func client(key string) string { return "playback:" + key }

func mapErr(err error) error {
	if errors.Is(err, cassette.ErrSessionClosed) || errors.Is(err, cassette.ErrDestroyed) {
		return playbacksession.ErrSessionEnded
	}
	return err
}

// Open prepares the copy session of a remux or audio decision.
func (t *Transcoder) Open(key, input string, src domain.Source, d domain.Decision) error {
	if _, err := t.Cassette(); err != nil {
		return err
	}
	var cs cassette.Source
	var err error
	if d.Path == domain.PathFull {
		enc := t.Encoder
		if enc == nil {
			enc = cassette.NVENC()
		}
		cs, err = cassette.EncodeSource(cassette.SessionKey(key), input, src, d, enc, t.BeforeProcess)
	} else {
		cs, err = cassette.CopySource(cassette.SessionKey(key), input, src, d)
	}
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sources == nil {
		t.sources = map[string]cassette.Source{}
	}
	t.sources[key] = cs
	return nil
}

func (t *Transcoder) Master(ctx context.Context, key, token string) (string, error) {
	c, src, err := t.get(key)
	if err != nil {
		return "", err
	}
	pl, err := c.SessionMaster(ctx, src, client(key), token)
	return pl, mapErr(err)
}

func (t *Transcoder) VideoIndex(ctx context.Context, key, quality, token string) (string, error) {
	c, src, err := t.get(key)
	if err != nil {
		return "", err
	}
	pl, err := c.SessionVideoIndex(ctx, src, cassette.Quality(quality), token)
	return pl, mapErr(err)
}

func (t *Transcoder) AudioIndex(ctx context.Context, key string, audio int32, token string) (string, error) {
	c, src, err := t.get(key)
	if err != nil {
		return "", err
	}
	pl, err := c.SessionAudioIndex(ctx, src, audio, token)
	return pl, mapErr(err)
}

func (t *Transcoder) VideoSegment(ctx context.Context, key, quality string, seg int32) (string, error) {
	c, src, err := t.get(key)
	if err != nil {
		return "", err
	}
	p, err := c.SessionVideoSegment(ctx, src, cassette.Quality(quality), seg, client(key))
	return p, mapErr(err)
}

func (t *Transcoder) AudioSegment(ctx context.Context, key string, audio, seg int32) (string, error) {
	c, src, err := t.get(key)
	if err != nil {
		return "", err
	}
	p, err := c.SessionAudioSegment(ctx, src, audio, seg, client(key))
	return p, mapErr(err)
}

// Qualities are the session's qualities: a copy session has the original only, a converted one
// its tiers.
func (t *Transcoder) Qualities(key string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	src, ok := t.sources[key]
	if !ok {
		return nil
	}
	if src.Encode != nil {
		out := make([]string, 0, len(src.Encode.Tiers))
		for _, tier := range src.Encode.Tiers {
			out = append(out, string(tier.Quality))
		}
		return out
	}
	return []string{string(cassette.Original)}
}

// AudioIndexes are the session's audio stream indexes (ffmpeg's a:N).
func (t *Transcoder) AudioIndexes(key string) []int32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	src, ok := t.sources[key]
	if !ok || src.MediaInfo == nil {
		return nil
	}
	out := make([]int32, 0, len(src.MediaInfo.Audios))
	for _, a := range src.MediaInfo.Audios {
		out = append(out, int32(a.Index))
	}
	return out
}

// Close ends the converter's session; its key is refused from then on.
func (t *Transcoder) Close(key string) {
	t.mu.Lock()
	_, ok := t.sources[key]
	delete(t.sources, key)
	t.mu.Unlock()
	if !ok {
		return
	}
	if c, err := t.Cassette(); err == nil {
		c.CloseSession(cassette.SessionKey(key))
	}
}
