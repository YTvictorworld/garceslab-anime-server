package cassette

import (
	"strings"
	"testing"
	"time"

	"seanime/internal/modules/playback/domain"

	"github.com/stretchr/testify/require"
)

// #376 review (TV simulator): after picking English (PATCH {audioTrack}, a new session with that
// track), the master playlist still marked the file's default (Japanese) DEFAULT=YES, players
// started on that rendition (audio/0/…) and the pick had no effect. The session's chosen track is
// the default and first rendition now, on the copy and the converted paths.
func TestTheMasterPlaylistDefaultsToTheChosenAudio(t *testing.T) {
	audioLines := func(master string) []string {
		var out []string
		for _, l := range strings.Split(master, "\n") {
			if strings.HasPrefix(l, "#EXT-X-MEDIA:TYPE=AUDIO") {
				out = append(out, l)
			}
		}
		return out
	}
	check := func(t *testing.T, cs Source) {
		t.Helper()
		lines := audioLines(GenerateMasterPlaylist(cs.MediaInfo, ladderFor(cs), "T"))
		require.Len(t, lines, 2)
		require.Contains(t, lines[0], `LANGUAGE="eng"`, "the chosen track comes first")
		require.Contains(t, lines[0], "DEFAULT=YES")
		require.Contains(t, lines[0], `URI="./audio/1/index.m3u8?token=T"`, "its own index")
		require.Contains(t, lines[1], `LANGUAGE="jpn"`)
		require.NotContains(t, lines[1], "DEFAULT=YES", "the file's default isn't the session's")
		// Picked by the viewer: the only rendition a player may select by itself.
		require.Contains(t, lines[0], "AUTOSELECT=YES")
		require.NotContains(t, lines[1], "AUTOSELECT")
	}

	src := copyTestSource() // Japanese (track 2) is the file's default; English is track 3
	t.Run("copy", func(t *testing.T) {
		d := domain.Decision{Path: domain.PathRemux, Video: domain.VideoPlan{Action: domain.ActionCopy},
			Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 3, Codec: domain.AudioAAC, Channels: 2, Chosen: true}}
		cs, err := CopySource("s-eng", "http://x", src, d)
		require.NoError(t, err)
		require.Equal(t, map[int32]AudioTranscodeDecision{1: {Copy: true, Codec: "copy", Channels: "2"}}, cs.Copy.Audio)
		check(t, cs)
	})
	t.Run("converted", func(t *testing.T) {
		enc := src
		enc.Video = &domain.VideoStream{Track: 1, Codec: domain.VideoHEVC, Profile: domain.ProfileHEVCMain10, BitDepth: 10, Width: 1920, Height: 1080}
		enc.Duration = 10 * time.Second
		enc.Seek = domain.SeekIndex{}
		d := fullDecision()
		d.Audio = domain.AudioPlan{Action: domain.ActionEncode, Track: 3, Codec: domain.AudioAAC, Channels: 2, BitrateKbps: 128, Chosen: true}
		cs, err := EncodeSource("s-eng-enc", "http://x", enc, d, NVENC(), nil)
		require.NoError(t, err)
		check(t, cs)
	})
	t.Run("the file's default chosen", func(t *testing.T) {
		d := domain.Decision{Path: domain.PathRemux, Video: domain.VideoPlan{Action: domain.ActionCopy},
			Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 2, Codec: domain.AudioDTS, Channels: 6}}
		cs, err := CopySource("s-jpn", "http://x", src, d)
		require.NoError(t, err)
		lines := audioLines(GenerateMasterPlaylist(cs.MediaInfo, ladderFor(cs), ""))
		require.Contains(t, lines[0], `LANGUAGE="jpn"`)
		require.Contains(t, lines[0], "DEFAULT=YES")
		require.NotContains(t, lines[1], "DEFAULT=YES")
		require.NotContains(t, strings.Join(lines, "\n"), "AUTOSELECT", "nobody picked it: the player's own rule may choose")
	})
}

// #376 review: a track title with a double quote or a line break broke the master playlist.
func TestAudioNamesAreQuotedSafely(t *testing.T) {
	src := copyTestSource()
	src.Audio[1].Name = "English \"Commentary\"\nby the staff"
	d := domain.Decision{Path: domain.PathRemux, Video: domain.VideoPlan{Action: domain.ActionCopy},
		Audio: domain.AudioPlan{Action: domain.ActionCopy, Track: 2, Codec: domain.AudioDTS, Channels: 6}}
	cs, err := CopySource("s-q", "http://x", src, d)
	require.NoError(t, err)
	master := GenerateMasterPlaylist(cs.MediaInfo, ladderFor(cs), "")
	require.Contains(t, master, `NAME="English 'Commentary' by the staff"`)
	for _, l := range strings.Split(master, "\n") {
		if strings.HasPrefix(l, "#EXT-X-MEDIA") {
			require.Equal(t, 0, strings.Count(l, `"`)%2, "balanced quotes: %s", l)
		}
	}
}
