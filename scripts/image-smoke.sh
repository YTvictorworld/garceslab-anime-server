#!/usr/bin/env bash
# Checks a built server image without starting the server: it runs as uid 1000 and its ffmpeg
# has what playback needs (the Matroska demuxer, the HLS and MPEG-TS muxers, AAC and libx264,
# and on amd64 the NVIDIA encoder and scaler). It can't open NVENC without a GPU: that is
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

exit "$failed"
