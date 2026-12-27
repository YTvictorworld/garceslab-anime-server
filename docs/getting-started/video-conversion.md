# Video conversion, lower qualities and subtitle recognition: the owner's guide
<!-- summary: Setting up the server for browser playback away from home: the NVIDIA card in compose.yaml, the Video conversion settings (limit and heat), what runs on the CPU and the GPU and when it stops for heat, disk use, OCR of image subtitles with Tesseract, the log lines and messages, and how to check each part -->

Since #100 (PR 2) the server can **repackage** a debrid stream for a browser that can't open the
file as it is, **convert its audio** (DTS, TrueHD, E-AC-3 → AAC), **convert its video** to lower
qualities (1080p, 720p, 480p, Auto) on an **NVIDIA graphics card** for watching away from home,
and read the text of **image subtitles** (PGS) with Tesseract. This page is what the owner sets
up and watches. What viewers see is in [Watching in the browser](../features/browser-playback.md)
and [Image subtitles to text](../features/image-subtitle-ocr.md).

## What needs what

| Feature | Needs | Without it |
|---|---|---|
| Direct play, repackaging, audio conversion | nothing (the image's ffmpeg, on the CPU, cheap) | — |
| Lower qualities and Auto | an NVIDIA card given to the container | the original plays (when the browser can), with "This server can't make lower qualities right now." |
| Image subtitles to text (OCR) | nothing (Tesseract is in the image; runs on the CPU, one thread) | — |
| Translation of an OCR track | the [subtitle translation](../features/subtitle-translation.md) set up | the OCR track is still shown |

The server **never converts video on the CPU** (one CPU conversion would fill the mini PC's
processor for one viewer). `GARCESLAB_VIDEO_ENCODER=x264` turns on a CPU encoder for development
machines and CI only.

## The graphics card in `compose.yaml`

The host needs the NVIDIA driver **520.56.06 or newer** (the test server has an RTX 3050 Laptop
4 GB on driver 595.71.05) and the
**NVIDIA Container Toolkit** with CDI (`nvidia-ctk cdi generate`; on NixOS
`hardware.nvidia-container-toolkit.enable = true`). Add to the server's service:

```yaml
    devices:
      - nvidia.com/gpu=all
    environment:
      NVIDIA_DRIVER_CAPABILITIES: "compute,video,utility"
```

(merge the `environment` line with the existing ones; `video` is what gives the container the
encoder, `utility` gives it `nvidia-smi` for the memory and temperature readings). Then
`docker compose up -d`.

**Check it:**

1. `docker compose exec garceslab-anime nvidia-smi` lists the card.
2. `docker compose exec garceslab-anime ffmpeg -hide_banner -f lavfi -i testsrc2=size=256x144:duration=1 -vf format=nv12,hwupload_cuda -c:v h264_nvenc -f null -`
   ends without an error.
3. **Settings → Transcoding / Direct Play → Video conversion** says "Video conversion: ready
   (NVIDIA GeForce RTX 3050 Laptop GPU, driver 595.71.05)". The server checks at start and after each save of
   the settings; the log has the same line (`playback: Video conversion: …`).

When it isn't ready the section says why, in the same words as the log:

| Message | What to do |
|---|---|
| "no NVIDIA GPU is available to the server" | the `devices` line is missing, or the toolkit/CDI isn't set up on the host |
| "the GPU driver is older than this server's video converter needs" | update the host driver (520.56.06 or newer) |
| "the server's video converter can't use the GPU" | `NVIDIA_DRIVER_CAPABILITIES` lacks `video`, or a custom ffmpeg path points to an ffmpeg without NVENC (leave **FFmpeg path** empty) |
| "the GPU didn't answer in time" / "the GPU couldn't open the video encoder" | look at `nvidia-smi` on the host; restart the container |
| "the server's video converter (ffmpeg) wasn't found" | a wrong **FFmpeg path** in the same settings page |

## The Video conversion settings

**Settings → Transcoding / Direct Play → Video conversion (debrid streams in the browser)**
(the owner's settings; saving needs the server password or a trusted local origin, like every
admin setting):

![The Video conversion section](../images/video-conversion-settings-after.webp)

(Screenshot with a simulated status: taken on a development machine without a GPU.)

| Setting | Default | What it does |
|---|---|---|
| **Videos converted at once** | 2 | How many videos the card converts at the same time, for all viewers. **0 turns video conversion off.** At most 32. |
| **Stop at CPU / GPU (°C)** | 85 / 82 | No new conversion starts at these temperatures (the median of the last readings). Running ones go on. |
| **Start again at CPU / GPU (°C)** | 75 / 72 | Conversions are accepted again at or under these. Must be under the stop temperature. |

Changes apply to the **next** conversion, without a restart. A setting never changed follows the
server's default. The hint under the limit is the guide measured on the test server's RTX 3050
Laptop (4 GB): with the translation model loaded about 800 MB of video memory is free and each
conversion takes 150 to 300 MB (about 290 MB when the card also decodes the video, about 140 MB
when it only encodes, as for a Hi10p file decoded on the CPU), and each needs 400 MB free to
start, so **about 2** at once. GeForce drivers also cap how many videos the encoder converts at
once: on the test server (driver 595.71.05, translation model unloaded) `TestNVENCSessionLimit`
ran **12** at once, and the driver refused the 13th ("incompatible client key") with 2 GB of
video memory still free. The default stays 2.

The section also shows how many conversions run now against the limit and the temperatures read.

**When the limit is reached or it's too hot**, a new start plays the original if the browser can
("The server is converting other videos right now…" / "The server is too hot to convert video
right now…"); on Auto the player tries again every 30 s. When the original can't play there
either, the start waits up to 60 s for a slot ("Waiting for the server to free a conversion slot
(1 ahead)"), then fails with a plain message. Each GPU ffmpeg also needs 400 MB of the card's
memory free when it starts (it waits up to 8 s for it).

## Heat: who stops when

The server reads the CPU and GPU temperatures once every 4 s for everyone, and each part decides
from the **median** of the last readings (one spike doesn't stop anything):

| Part | Stops at | Starts again at | What stops |
|---|---|---|---|
| Subtitle translation | CPU 82 °C, GPU 80 °C | CPU 70, GPU 65 | new translation batches (settings: Translation) |
| Video conversion | CPU 85 °C, GPU 82 °C | CPU 75, GPU 72 | new conversions (settings above) |
| OCR of image subtitles | CPU 90 °C | CPU 85 | the next image (fixed) |

Translation pauses first, so the person watching keeps priority.

**A conversion that runs is never stopped for heat**: the limits above only refuse new
conversions; a running one goes on, and starts its next part (after a seek, a quality switch or
the next three minutes) whatever the temperature. What keeps it cool is that the server converts
**only a little ahead of the viewer**: each ffmpeg of a playback session reads the episode at 1.5
times playing speed after a first 30 seconds read at once, and converts at most three minutes of
video; the next part starts when the player comes near its end. Measured on the test server
before this: NVENC converts 6 to 9.5 times faster than the episode plays, and a Hi10p episode
(decoded on the CPU) took about 3 cores flat out and drove the CPU from 66 to 91 °C within
seconds; paced, the same conversion needs about a sixth of that. The CPU decoder of such a file
also uses at most 2 threads. The readings come from the same
places as the translation's ([where they come from](../features/subtitle-translation.md)): the
CPU from the host's `/sys` (thermal zones, else hwmon), the GPU from the file the language model's
sidecar writes (`/llm-status/gpu-temp`). When they can't be read the log says "the CPU and GPU
temperatures can't be read; video conversion won't stop when the machine runs hot", and nothing
stops for heat.

## Disk

| What | Where (in the container) | Limit |
|---|---|---|
| Repackaged and converted segments | the transcoder's folder, `…/playback-sessions/` | 1.5 GB per session, 4 GB for all (oldest segments first, never the playing one or the next three); a session's folder goes when it ends (60 s without requests) |
| The episode files the converter reads (a window of each, cached) | the transcode folder, `…/playback-sources/` (on the data volume, not the RAM disk) | 512 MB per session, 1.5 GB for all (the least recently read parts first, fetched again if needed); a session's folder goes when it ends, and leftovers at the server's start |
| OCR tracks | `/home/seanime/.config/Seanime/playback-ocr/` and the `ocr_tracks` table of `seanime.db` | 256 MB; past it the least recently read tracks go |

## Image subtitles to text (OCR)

Tesseract 5 with English, French and Spanish is in the image; nothing to set up. When a debrid
stream starts and the subtitles the profile wants are only images (no text track in a preferred
language, English or French), the server reads the image track **once per file** in the
background and adds "English (OCR, automatic)" to the players, and the translation uses it
([details](../features/image-subtitle-ocr.md)).

- **Load:** one image at a time, one CPU thread, at low priority (`nice 10`), 10 s per image at
  most, reading the file at 6 MB/s. An episode takes seconds to a few minutes.
- **Log:** one line per track: `playback: OCR of an image subtitle track` with the kept, dropped
  and skipped lines and the time it took.
- **Failures:** a track that fails is tried again after 1 h, then 6 h, then 24 h, and given up
  after 4 failures. A read of the file that ends before the file does (the debrid service closing
  or refusing the connection partway) and a run that read no image at all are failures, never an
  empty finished track; a finished track with no line kept isn't translated. A track cut short by a server stop is tried again at the next start.
- **Check it:** `docker compose exec garceslab-anime tesseract --list-langs` lists `eng`, `fra`, `spa`.

## Where viewers connect from

The server tells **home** (LAN), **tailnet** (Tailscale) and **internet** apart. For **access**
the tailnet counts as home, as before: the internet needs the server password. For the **default
quality** the tailnet is away from home: a browser there starts on **Auto**, at home on
**Original**. Playback links carry a token bound to the session and the device, and never appear
in the logs.

**Auto uses the graphics card only when it's needed** (owner decision, 2026-12-26): when the
browser's last measured speed to the server is at least 1.5 times the release's bitrate and the
server can copy the video (repackaging, on the CPU), Auto plays the original ("Auto
(Original)"). When the speed is measured and too low, Auto converts as before. When the speed
isn't known yet (the first episode in a browser) or the release's bitrate can't be read, Auto
starts on the original too, and the player asks for a converted quality as soon as the original
stalls; from then on that episode stays converted. The decision's log line says which ("Auto
quality chosen; the connection is fast enough for the original…", "…the connection's speed isn't
known yet…", "…the original stalled on this connection…").

## Settings and variables

| Variable | Default | What it does |
|---|---|---|
| `NVIDIA_DRIVER_CAPABILITIES` | — | `compute,video,utility` with the card (see above) |
| `GARCESLAB_VIDEO_ENCODER` | — | `x264`: convert on the CPU (development machines and CI only; never on the server) |
| `SEANIME_MAX_VIEWERS` | `3` | viewing slots; a browser's playback session takes one ([configuration](configuration.md)) |

The rest is in the web settings described above.
