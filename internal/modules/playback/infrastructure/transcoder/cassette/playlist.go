package cassette

import (
	"fmt"
	"math"
	"seanime/internal/modules/playback/infrastructure/transcoder/videofile"
	"strings"
)

// playlist generation

// GenerateMasterPlaylist builds the hls master playlist using the quality ladder
func GenerateMasterPlaylist(info *videofile.MediaInfo, ladder []QualityLadderEntry, token string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")

	if info.Video == nil {
		// just list audio tracks if audio only
		writeAudioTracks(&b, info, token)
		return b.String()
	}

	// The codec advertized for transcoded variants. Original uses the source's actual codec when known.
	transcodedCodec := "avc1.640028" // h264 High L4.0 safe default

	tokenSuffix := ""
	if token != "" {
		tokenSuffix = "?token=" + token
	}

	for _, entry := range ladder {
		b.WriteString("#EXT-X-STREAM-INF:")

		if entry.AvgBitrate > 0 {
			// A converted tier's own rates and size.
			fmt.Fprintf(&b, "AVERAGE-BANDWIDTH=%d,", entry.AvgBitrate)
			fmt.Fprintf(&b, "BANDWIDTH=%d,", max(entry.MaxBitrate, entry.AvgBitrate))
			fmt.Fprintf(&b, "RESOLUTION=%dx%d,", entry.Width, entry.Height)
			fmt.Fprintf(&b, "CODECS=\"%s,mp4a.40.2\",", transcodedCodec)
		} else if entry.Quality == Original {
			// use actual source properties
			avg, peak := EffectiveBitrate(Original, info.Video.Bitrate)
			fmt.Fprintf(&b, "AVERAGE-BANDWIDTH=%d,", avg)
			fmt.Fprintf(&b, "BANDWIDTH=%d,", peak)
			fmt.Fprintf(&b, "RESOLUTION=%dx%d,", info.Video.Width, info.Video.Height)
			codec := transcodedCodec
			if entry.OriginalCanTransmux && info.Video.MimeCodec != nil {
				codec = *info.Video.MimeCodec
			}
			fmt.Fprintf(&b, "CODECS=\"%s,mp4a.40.2\",", codec)
		} else {
			// use quality-specific bitrates capped at source
			avg, peak := EffectiveBitrate(entry.Quality, info.Video.Bitrate)
			fmt.Fprintf(&b, "AVERAGE-BANDWIDTH=%d,", avg)
			fmt.Fprintf(&b, "BANDWIDTH=%d,", peak)
			fmt.Fprintf(&b, "RESOLUTION=%dx%d,", entry.Width, entry.Height)
			fmt.Fprintf(&b, "CODECS=\"%s,mp4a.40.2\",", transcodedCodec)
		}

		b.WriteString("AUDIO=\"audio\",")
		b.WriteString("CLOSED-CAPTIONS=NONE\n")
		fmt.Fprintf(&b, "./%s/index.m3u8%s\n", entry.Quality, tokenSuffix)
	}

	writeAudioTracks(&b, info, token)
	return b.String()
}

// writeAudioTracks appends audio track entries to the playlist
func writeAudioTracks(b *strings.Builder, info *videofile.MediaInfo, token string) {
	tokenSuffix := ""
	if token != "" {
		tokenSuffix = "?token=" + token
	}
	for _, audio := range info.Audios {
		b.WriteString("#EXT-X-MEDIA:TYPE=AUDIO,")
		b.WriteString("GROUP-ID=\"audio\",")
		if audio.Language != nil {
			fmt.Fprintf(b, "LANGUAGE=\"%s\",", quotedString(*audio.Language))
		}
		switch {
		case audio.Title != nil:
			fmt.Fprintf(b, "NAME=\"%s\",", quotedString(*audio.Title))
		case audio.Language != nil:
			fmt.Fprintf(b, "NAME=\"%s\",", quotedString(*audio.Language))
		default:
			fmt.Fprintf(b, "NAME=\"Audio %d\",", audio.Index)
		}
		if audio.IsDefault {
			b.WriteString("DEFAULT=YES,")
		}
		if audio.Chosen {
			b.WriteString("AUTOSELECT=YES,")
		}

		ch := audio.Channels
		if ch == 0 {
			ch = 2
		}
		fmt.Fprintf(b, "CHANNELS=\"%d\",", ch)
		fmt.Fprintf(b, "URI=\"./audio/%d/index.m3u8%s\"\n", audio.Index, tokenSuffix)
	}
}

// quotedString makes s fit an HLS quoted string, which can't hold a double quote or a line break
// (a track title with one broke the whole master playlist; #376 review).
func quotedString(s string) string {
	return strings.NewReplacer(`"`, "'", "\r", " ", "\n", " ").Replace(s)
}

// GenerateVariantPlaylist builds a variant playlist listing every segment. Its target duration
// is the longest listed segment rounded up (HLS requires it to be at least every segment's
// length; at least 4, the value it always had): segments copied from a file are cut on its
// keyframes and can last up to 15 s.
func GenerateVariantPlaylist(ki *KeyframeIndex, duration float64, token string) string {
	tokenSuffix := ""
	if token != "" {
		tokenSuffix = "?token=" + token
	}
	var segments strings.Builder
	longest := 0.0
	add := func(seg int32, length float64) {
		longest = max(longest, length)
		fmt.Fprintf(&segments, "#EXTINF:%.6f\n", length)
		fmt.Fprintf(&segments, "segment-%d.ts%s\n", seg, tokenSuffix)
	}

	length, isDone := ki.Length()
	for seg := int32(0); seg < length-1; seg++ {
		add(seg, ki.Get(seg+1)-ki.Get(seg))
	}
	// Final segment, include only when extraction is complete
	if isDone && length > 0 {
		add(length-1, duration-ki.Get(length-1))
	}

	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	b.WriteString("#EXT-X-VERSION:6\n")
	b.WriteString("#EXT-X-PLAYLIST-TYPE:EVENT\n")
	b.WriteString("#EXT-X-START:TIME-OFFSET=0\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", targetDuration(longest))
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	b.WriteString("#EXT-X-INDEPENDENT-SEGMENTS\n")
	b.WriteString(segments.String())
	if isDone && length > 0 {
		b.WriteString("#EXT-X-ENDLIST")
	}
	return b.String()
}

// targetDuration is the playlist's EXT-X-TARGETDURATION for its longest segment: the length
// rounded to the nearest second must not exceed it (RFC 8216 §4.3.3.1), so it is rounded up, and
// never under 4.
func targetDuration(longest float64) int {
	return max(4, int(math.Ceil(longest-0.0005)))
}
