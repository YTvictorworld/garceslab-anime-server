#!/usr/bin/env sh
# Generates the small test videos for every format the server and the players must handle
# (docs/development/test-videos.md): six-second clips of ffmpeg's test pattern and a sine tone, so
# nothing copyrighted is used. They are not committed: run this script to make them.
#
# Usage:
#   scripts/fixtures/make-transcode-fixtures.sh [output folder]   # default: test/fixtures/media
#
# Needs ffmpeg with libx264, libx265 and libopus (Debian/Ubuntu's ffmpeg package has them) and Go
# (the image subtitles are drawn by internal/testutil/pgsfixture, since ffmpeg can't encode PGS).
# The Go test internal/modules/playback/infrastructure/matroska/fixtures_test.go runs this script
# and checks that each file is what its name says (MEDIA_FIXTURES=1).
set -eu

root="$(cd "$(dirname "$0")/../.." && pwd)"
out="${1:-$root/test/fixtures/media}"
mkdir -p "$out"
out="$(cd "$out" && pwd)"
work="$out/.work"
rm -rf "$work"
mkdir -p "$work"
trap 'rm -rf "$work"' EXIT

for tool in ffmpeg go; do
    command -v "$tool" >/dev/null 2>&1 || { echo "make-transcode-fixtures: $tool is required" >&2; exit 1; }
done

# The image subtitles (PGS) and the font attached to the ASS track.
(cd "$root" && go run ./internal/testutil/pgsfixture/cmd/make-pgs-fixtures "$work")

ff() {
    ffmpeg -hide_banner -loglevel error -nostdin -y "$@"
}

DURATION=6
VIDEO_IN="testsrc2=size=1280x720:rate=24:duration=$DURATION"
AUDIO_IN="sine=frequency=440:sample_rate=48000:duration=$DURATION"
# H.264 High 8-bit, a keyframe every 2 s (veryfast keeps the High profile's 8x8 transform).
H264="-c:v libx264 -preset veryfast -profile:v high -pix_fmt yuv420p -crf 32 -g 48 -keyint_min 48 -sc_threshold 0"
COMMON="-map_metadata -1 -metadata title= -fflags +bitexact"

# 1. H.264 + AAC stereo, with ASS subtitles (their font attached) and SRT subtitles.
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" \
    -i "$root/scripts/fixtures/sample.ass" -i "$root/scripts/fixtures/sample.srt" \
    -map 0:v -map 1:a -map 2:s -map 3:s $H264 -c:a aac -b:a 128k -ac 2 \
    -c:s:0 ass -c:s:1 srt \
    -metadata:s:a:0 language=jpn -metadata:s:s:0 language=eng -metadata:s:s:0 title="English (ASS)" \
    -metadata:s:s:1 language=spa -metadata:s:s:1 title="Spanish (SRT)" \
    -attach "$work/go-regular.ttf" -metadata:s:t:0 mimetype=application/x-truetype-font -metadata:s:t:0 filename=go-regular.ttf \
    $COMMON "$out/h264-aac.mkv"

# 2. The same video and audio in MP4 (index at the start).
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -map 0:v -map 1:a $H264 -c:a aac -b:a 128k -ac 2 \
    -movflags +faststart $COMMON "$out/h264-aac.mp4"

# 3. Two audio tracks: AAC stereo (Japanese, default) and AC-3 5.1 (English), for switching.
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -f lavfi -i "$AUDIO_IN" \
    -map 0:v -map 1:a -map 2:a $H264 -c:a:0 aac -b:a:0 128k -ac:a:0 2 -c:a:1 ac3 -b:a:1 384k -ac:a:1 6 \
    -metadata:s:a:0 language=jpn -metadata:s:a:1 language=eng -disposition:a:0 default -disposition:a:1 0 \
    $COMMON "$out/h264-dual-audio.mkv"

# 3b. Two audio tracks whose FIRST can't be played by a browser: DTS 5.1 at 440 Hz (English,
# default), then AAC stereo at 1 kHz (Japanese). The tones differ so a test can tell which track a
# player picked.
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -f lavfi -i "sine=frequency=1000:sample_rate=48000:duration=$DURATION" \
    -map 0:v -map 1:a -map 2:a $H264 -c:a:0 dca -strict -2 -b:a:0 768k -ac:a:0 6 -c:a:1 aac -b:a:1 128k -ac:a:1 2 \
    -metadata:s:a:0 language=eng -metadata:s:a:1 language=jpn -disposition:a:0 default -disposition:a:1 0 \
    $COMMON "$out/h264-dts-then-aac.mkv"

# 4. Hi10p (H.264 High 10) + FLAC 5.1.
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -map 0:v -map 1:a \
    -c:v libx264 -preset veryfast -profile:v high10 -pix_fmt yuv420p10le -crf 32 -g 48 \
    -c:a flac -ac 6 $COMMON "$out/hi10p-flac51.mkv"

# 5. HEVC Main 10 + Opus stereo.
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -map 0:v -map 1:a \
    -c:v libx265 -preset ultrafast -pix_fmt yuv420p10le -crf 32 -x265-params "log-level=error:keyint=48" -tag:v hvc1 \
    -c:a libopus -b:a 96k -ac 2 $COMMON "$out/hevc10-opus.mkv"

# 6-10. H.264 with each audio codec a browser or the TV may not play.
audio_fixture() { # name, audio options...
    name="$1"
    shift
    ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -map 0:v -map 1:a $H264 "$@" $COMMON "$out/$name"
}
audio_fixture h264-ac3.mkv -c:a ac3 -b:a 384k -ac 6
audio_fixture h264-eac3.mkv -c:a eac3 -b:a 384k -ac 6
audio_fixture h264-dts.mkv -c:a dca -strict -2 -b:a 768k -ac 6
audio_fixture h264-truehd.mkv -c:a truehd -strict -2 -ac 6
audio_fixture h264-flac51.mkv -c:a flac -ac 6

# 11. Image subtitles: a clean dialogue track and a sign-like track (two slanted objects).
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -i "$work/dialogue.sup" -i "$work/signs.sup" \
    -map 0:v -map 1:a -map 2:s -map 3:s $H264 -c:a aac -b:a 128k -ac 2 -c:s copy \
    -metadata:s:s:0 language=eng -metadata:s:s:0 title="Dialogue" \
    -metadata:s:s:1 language=eng -metadata:s:s:1 title="Signs" \
    $COMMON "$out/h264-aac-pgs.mkv"

# 12. No seek index: Matroska written to a pipe has no Cues (the output can't be rewound).
ff -f lavfi -i "$VIDEO_IN" -f lavfi -i "$AUDIO_IN" -map 0:v -map 1:a $H264 -c:a aac -b:a 128k -ac 2 \
    $COMMON -f matroska pipe:1 >"$out/h264-aac-no-cues.mkv"

# 13. Sparse seek index: 45 s with a keyframe only every 20 s.
ff -f lavfi -i "testsrc2=size=640x360:rate=24:duration=45" -f lavfi -i "sine=frequency=440:sample_rate=48000:duration=45" \
    -map 0:v -map 1:a -c:v libx264 -preset veryfast -profile:v high -pix_fmt yuv420p -crf 36 \
    -g 480 -keyint_min 480 -sc_threshold 0 -c:a aac -b:a 64k -ac 2 $COMMON "$out/h264-aac-sparse-cues.mkv"

# 14. Cut-off file: the first 60 % of fixture 1 (a download that stopped half-way).
size=$(wc -c <"$out/h264-aac.mkv")
head -c $((size * 60 / 100)) "$out/h264-aac.mkv" >"$out/h264-aac-cut.mkv"

echo "make-transcode-fixtures: wrote $(ls "$out" | wc -l | tr -d ' ') files to $out"
