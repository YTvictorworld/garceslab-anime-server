#!/usr/bin/env bash
# Checks a built server image without starting the server: it runs as uid 1000 and its ffmpeg
# has what playback needs (the Matroska demuxer, the HLS and MPEG-TS muxers, AAC and libx264,
# and on amd64 the NVIDIA encoder and scaler), and Tesseract has the OCR languages. It can't open NVENC without a GPU: that is
# checked by hand on the GPU machine (docs/development/dependencies.md).
#
#   scripts/image-smoke.sh garceslab-anime-server:ci
set -euo pipefail

image="${1:?usage: scripts/image-smoke.sh <image>}"
failed=0

run() { docker run --rm --network none --entrypoint "$1" "$image" "${@:2}"; }

# expect <what> <list> <name>: the name must be a whole word of the list's second column
expect() {
	if awk -v n="$3" '$2 == n { found = 1 } END { exit !found }' <<<"$2"; then
		echo "ok: $1 $3"
	else
		echo "MISSING: $1 $3" >&2
		failed=1
	fi
}

uid="$(run id -u)"
if [[ "$uid" == "1000" ]]; then echo "ok: runs as uid 1000"; else echo "WRONG: runs as uid $uid" >&2; failed=1; fi

# Read whole, then cut: piping into head would end docker's output early (SIGPIPE + pipefail).
version="$(run ffmpeg -hide_banner -version)"
echo "${version%%$'\n'*}"
version="$(run ffprobe -hide_banner -version)"
echo "${version%%$'\n'*}"

demuxers="$(run ffmpeg -hide_banner -demuxers)"
muxers="$(run ffmpeg -hide_banner -muxers)"
encoders="$(run ffmpeg -hide_banner -encoders)"
filters="$(run ffmpeg -hide_banner -filters)"

expect demuxer "$demuxers" matroska,webm
expect muxer "$muxers" hls
expect muxer "$muxers" mpegts
expect encoder "$encoders" aac
expect encoder "$encoders" libx264

arch="$(docker image inspect -f '{{.Architecture}}' "$image")"
if [[ "$arch" == "amd64" ]]; then
	expect encoder "$encoders" h264_nvenc
	expect filter "$filters" scale_cuda
else
	echo "skip: NVIDIA checks ($arch image; jellyfin-ffmpeg has NVENC on amd64 only)"
fi

# Tesseract OCR (#100 step 15) with the plan's three languages.
tversion="$(run tesseract --version 2>&1)"
echo "${tversion%%$'\n'*}"
langs="$(run tesseract --list-langs 2>&1 | tail -n +2)"
for l in eng fra spa; do
	if grep -qx "$l" <<<"$langs"; then echo "ok: tesseract language $l"; else echo "MISSING: tesseract language $l" >&2; failed=1; fi
done
# The recognition check renders "OCR 42" with the image's own ffmpeg (drawtext) and reads it back.
# drawtext needs a font; when the image has none, only the languages above are checked.
if png="$(docker run --rm --network none --entrypoint ffmpeg "$image" -hide_banner -loglevel error \
	-f lavfi -i "color=white:s=360x80,drawtext=text='OCR 42':fontsize=48:fontcolor=black:x=20:y=15" \
	-frames:v 1 -f image2pipe -vcodec png - 2>/dev/null | base64 -w0)" && [[ -n "$png" ]]; then
	text="$(base64 -d <<<"$png" | docker run --rm -i --network none --entrypoint tesseract "$image" stdin stdout -l eng --psm 7 2>/dev/null | tr -d '\n')"
	if [[ "$text" == *"OCR 42"* ]]; then echo "ok: tesseract read \"$text\""; else echo "WRONG: tesseract read \"$text\"" >&2; failed=1; fi
else
	echo "skip: tesseract recognition (no font for ffmpeg's drawtext in the image)"
fi

exit "$failed"
