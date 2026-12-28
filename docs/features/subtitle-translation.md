# Automatic Spanish subtitles
<!-- summary: Spanish subtitles translated on your own server by a local language model when a file has none: how it works, running the GPU container, settings, the API for the TV, privacy and limits -->

When an episode's file has no Spanish subtitles, the server can make a Spanish track from the
file's own English (or French, …) subtitles with a language model that runs **on your server**.
The track is called "Español latino (traducción automática)" (or "Español de España …") and
shows its percentage in the subtitle list while it is being made. The part around where you are
watching is translated first, so it is ready after a few seconds; the rest follows in the
background.

The implementation plan, with the order of the code, is in
[subtitle-translation-implementation.md](subtitle-translation-implementation.md).

## What you notice

- **Files with Spanish are never translated.** Any complete Spanish track counts (`spa`, `es`,
  `es-419`, "Español", "Latino"…); forced tracks and "Signs/Songs" tracks don't.
- **Quality:** "good enough to follow the episode", below a good fansub. The track always says
  "(traducción automática)". Openings, endings and karaoke are copied as they are; simple on-screen
  signs are translated; complex animated signs are left alone.
- **While it is being made**, parts not translated yet show the original line in italics,
  semi-transparent (only inside the translated track; the file's own tracks never change). A
  profile can choose to show nothing there instead.
- **A started translation always finishes**, even if you stop watching, close the app or the
  server restarts. Only cancelling it in Settings → Translation stops it. It translates the whole
  episode, not only the part around you: after the urgent window and the stretch ahead of you it
  goes on in the background (behind any urgent work). If some subtitle lines of the file can't be
  read (a damaged block), they are skipped; if reading keeps failing, the episode is finished with
  the lines that could be read instead of waiting at 99 %.
- **Translations are kept** (about 30–80 KB per episode). They are not deleted automatically
  unless you set a retention in the settings (at least 90 days) or a size cap.
- **The next episode is prepared while you watch**: at half the episode the server picks the
  release for the next one once (with your profile's rules); if it has no Spanish, it is
  translated ahead, and pressing Next uses that same release. If the next episode hasn't aired,
  it waits in the airing queue and is translated as soon as a cached release appears.
- Two people watching the same file share one translation.
- **In the web player** (a debrid stream played in the browser, as it is or converted by the
  server) the track shows up in the
  subtitle list the same way, with its percentage while it is being made, and fills in as lines
  arrive. A profile whose first subtitle language is Spanish and whose file has no real Spanish
  track switches to it by itself once it has translated lines around where you are watching
  (until then the player's usual choice stays, e.g. English); a track you picked yourself (in the
  menu, with the keyboard, or from outside the player), even the one the player had chosen, is
  never changed, and a forced or "Signs" track never wins over it. With "translate automatically" off,
  an existing translation is still in the list, but never chosen by itself. Seanime's own
  "Translation" panel (Google) is a different thing and is left as it was.

## Privacy

Nothing leaves the server: no external translation service and no uploads. The language model
runs in its own container on your network without published ports. Logs never contain subtitle
text or stream links (except with `SEANIME_SUBTRANSLATE_DEBUG_TEXT=1`, for development only).
The API key of the language server, if you set one, is never sent to the browser.

## Running the language model

The server talks to any server with the OpenAI API (`/v1/chat/completions`, `/v1/models`). The
chosen setup (the maintainer's decision) is **llama.cpp's `llama-server` behind `llama-swap`**,
which loads the model on demand and unloads it after a few idle minutes (the server asks for it
only when a translation is about to run, never just because a stream starts: a file already
translated or with Spanish leaves the GPU's memory to the video converter), with
**Qwen3-4B-Instruct-2507 at IQ4_XS** (~2.3 GB, Apache-2.0) for the default preset `equilibrado`.
It fits entirely on a 4 GB GPU, so the first chunk of an episode is ready in a few seconds. The
`calidad` preset is optional and not installed.

Why IQ4_XS (measured on the test server against Q4_K_M): the same translation quality, a better
answer format (0 line-count or tag errors in 120+ answers), about 20 % faster (48 tokens/s) and
about 200 MB less GPU memory; it needs no importance matrix. **Q4_K_M** (~2.5 GB) stays the
fallback: quantize to `Q4_K_M` in step 3 and change the file name in `llama-swap.yaml`.

### Getting the model (once, by hand)

The server never downloads models. Get the model once from the **official Qwen repository** on
Hugging Face, [`Qwen/Qwen3-4B-Instruct-2507`](https://huggingface.co/Qwen/Qwen3-4B-Instruct-2507),
and check every large file against the SHA-256 that Hugging Face publishes for it (each file's
page shows it as "SHA256", its LFS object id). Qwen publishes this release only as safetensors
(there is no official GGUF of the 2507 version), so it is converted and quantized locally with
llama.cpp, the same build as the container, instead of trusting a third-party GGUF.

```sh
# 1. Download the official files at a fixed revision (no account needed; Apache-2.0).
REV=cdbee75f17c01a7cc42f958dc650907174af0554      # the revision checked on 2026-12-21
mkdir -p qwen3-4b-2507 && cd qwen3-4b-2507
for f in config.json generation_config.json merges.txt model.safetensors.index.json \
         tokenizer.json tokenizer_config.json vocab.json LICENSE \
         model-00001-of-00003.safetensors model-00002-of-00003.safetensors model-00003-of-00003.safetensors; do
  curl -fL -o "$f" "https://huggingface.co/Qwen/Qwen3-4B-Instruct-2507/resolve/$REV/$f"
done

# 2. Check the large files against the SHA-256 published for that revision (the same values
#    as on each file's Hugging Face page):
sha256sum -c <<'SUMS'
75311d91bb08cf0b882913da464a1e722a31fb44db35208663487efb7a3d8ed6  model-00001-of-00003.safetensors
0b48adbb1f60e901153d91907ba11ce63bd4b8b584482e730f48808d055dfba1  model-00002-of-00003.safetensors
7dd39ccca5e4de123c74c14af44c9bf2eb75df33b4614382af0134528e060d5d  model-00003-of-00003.safetensors
aeb13307a71acd8fe81861d94ad54ab689df773318809eed3cbe794b4492dae4  tokenizer.json
SUMS
cd ..

# 3. Convert to GGUF and quantize to IQ4_XS with llama.cpp (pin the same version as the
#    llama-swap image; the "full" image has the converter and llama-quantize). IQ4_XS needs no
#    importance matrix. For the Q4_K_M fallback, write Q4_K_M instead of IQ4_XS.
docker run --rm -v "$PWD:/work" ghcr.io/ggml-org/llama.cpp:full-<pinned-version> \
  --convert /work/qwen3-4b-2507 --outtype f16 --outfile /work/qwen3-4b-2507-f16.gguf
docker run --rm -v "$PWD:/work" ghcr.io/ggml-org/llama.cpp:full-<pinned-version> \
  --quantize /work/qwen3-4b-2507-f16.gguf /work/Qwen3-4B-Instruct-2507-IQ4_XS.gguf IQ4_XS

# 4. Keep the result's hash next to it, then copy the GGUF into the models volume.
sha256sum Qwen3-4B-Instruct-2507-IQ4_XS.gguf | tee Qwen3-4B-Instruct-2507-IQ4_XS.gguf.sha256
```

If `sha256sum -c` reports anything but `OK`, delete the files and download them again.

### The container

The whole stack in one file, with the server, this container and the temperature sidecar, is in
[deploy/compose.example.yaml](../../deploy/compose.example.yaml) (the `translation` profile;
[how to use it](../getting-started/self-hosting-webos.md#optional-automatic-spanish-subtitles)).
Example compose service (pin the image tag or digest):

```yaml
  llm:
    container_name: garceslab-llm
    image: ghcr.io/mostlygeek/llama-swap:cuda   # pin a tag or digest
    restart: unless-stopped
    devices: ["nvidia.com/gpu=all"]             # CDI (NixOS: hardware.nvidia-container-toolkit)
    command: ["--config", "/config/llama-swap.yaml", "--listen", ":8080"]
    volumes:
      - llm_models:/models
      - ./llm/llama-swap.yaml:/config/llama-swap.yaml:ro
    security_opt: ["no-new-privileges:true"]
    # no "ports:": only the server reaches it, on the project's network
```

```yaml
# llm/llama-swap.yaml (also in the repository: deploy/llm/llama-swap.yaml)
models:
  equilibrado:
    cmd: llama-server --port ${PORT} -m /models/Qwen3-4B-Instruct-2507-IQ4_XS.gguf -ngl 99 -c 8192 -np 1 --poll 0 -t 2 -fa on --cache-type-k q8_0 --cache-type-v q8_0 --jinja --no-webui
    env:
      - "LD_PRELOAD=/config/libblocksync.so"   # REQUIRED on laptop GPUs, see "Heat" below
    ttl: 300
```

and mount the shim next to the config: `- ./llm/libblocksync.so:/config/libblocksync.so:ro`.

**On a 4 GB GPU (the RTX 3050 Laptop) use `-c 8192 -np 1`**, as above: `-c 16384 -np 2` does not
fit (the compute buffers fail with "cudaMalloc out of memory" and llama-server exits; measured on
the test server). One request runs at a time, with an 8192-token context. The server's settings
match it by default: "model slots" 1 and "context per request" 8192; a batch whose prompt (rules,
glossary, context lines, the lines) and answer wouldn't fit in the context is sent in halves. With
a bigger GPU, raise `-c`/`-np` and set the same numbers in Settings → Translation (context per
request = `-c` ÷ `-np`). `--poll 0` and `-t 2` keep llama-server from busy-polling the CPU between
requests.

Then in the web: **Settings → Translation** → enable, URL `http://garceslab-llm:8080/v1`, **Test
connection**. The model name per preset must match llama-swap's (`equilibrado` by default).

### Heat: the CUDA busy-wait (required on laptop GPUs)

By default the CUDA runtime makes the thread that waits for the GPU **spin**: llama-server's main
thread sits at ~99 % of a CPU core during every request. On the mini PC that took the CPU to about
92 °C within a minute. The fix is a tiny `LD_PRELOAD` shim, `deploy/llm/blocksync.c`, that sets
`cudaDeviceScheduleBlockingSync` (the driver's "blocking sync") on the GPU before llama.cpp creates
its context, so waiting sleeps instead. Measured on the test server: llama-server at ~5 % CPU, the
CPU at about 68–70 °C, and only 1–3 % less speed. **It is required on laptop GPUs.**

Build it once with the same C library as the llama-swap image (check with `docker run --rm
--entrypoint cat <image> /etc/os-release` and use that distribution's image; a library built on a
newer system may not load in an older one):

```sh
# in the folder with llama-swap.yaml (llm/), e.g. for an Ubuntu 24.04 based image
docker run --rm -v "$PWD:/w" -w /w ubuntu:24.04 sh -c \
  'apt-get update -qq && apt-get install -y -qq gcc >/dev/null && gcc -O2 -shared -fPIC -o libblocksync.so blocksync.c -ldl'
```

At start, llama-server's log shows `blocksync: init=0 dev0 flags=4 -> 0` when it worked.
`LD_PRELOAD` is inherited by every program llama-server (or llama-swap, when set on the model)
starts; the shim only changes how CUDA waits, so that is harmless, but set it per model in
`llama-swap.yaml` (as above), not for the whole container.

Other heat sources: a background process at 99 % CPU on the host (a browser kiosk, for example)
adds its own heat to the GPU's; check `top` on the host when the machine runs hot.

### Memory of the model container

On the test server the `llm` container's memory grew from about 360 MB to about 1.2 GB while
translating and didn't drop after a cancel. That is most likely llama-server's **prompt cache in
RAM**: recent builds keep earlier prompts in host memory to reuse them (the long system prompt is
the same for every batch), up to `--cache-ram` MiB (8192 by default in the builds that have it).
It isn't a leak: it stops growing at the limit and goes away when llama-swap unloads the model
(`ttl: 300`, five idle minutes). To cap it, add `--cache-ram 512` (MiB; `0` turns it off, at the
cost of re-reading the system prompt each time) to the `cmd` line, after checking that the
pinned build has the flag: `docker run --rm --entrypoint /app/llama-server <image> --help | grep
cache-ram`.

### Thermal guard

The server pauses translation when the machine runs hot and continues when it has cooled down. It
reads the CPU and GPU temperatures every 5 s and uses the **median of the last 3 readings**: a
single CPU reading can jump 15–25 °C for less than 5 s, even when idle. It pauses when the CPU
median is at or above **82 °C** or the GPU median at or above **80 °C**, and resumes when the CPU is
at or below **70 °C** and the GPU at or below **65 °C** (Settings → Translation → Advanced; a chunk
already running finishes). The live status shows the temperatures and whether it is paused. If no
temperature can be read, nothing pauses and the log warns once.

**Gentle pacing (optional):** "pause between batches" (Settings → Translation → Advanced, 0 s by
default) waits that long after each request to the model. It keeps the GPU under about 70 °C and
the fans quieter: 4 s after each 15-line batch kept the GPU at 66–69 °C and the CPU at 65–67 °C on
the test server, at about 56 % of the throughput.

Where the readings come from (the server's container has no GPU):

- **CPU:** the kernel's thermal zones (`/sys/class/thermal`, the `x86_pkg_temp` zone on Intel),
  else hwmon's `coretemp`/`k10temp`. A container usually sees the host's through its read-only
  `/sys`; if not, mount it: `- /sys/class/thermal:/host/thermal:ro` and set
  `SEANIME_SUBTRANSLATE_THERMAL_DIR=/host/thermal` (`SEANIME_SUBTRANSLATE_HWMON_DIR` likewise).
- **GPU:** a small sidecar next to the language model writes `nvidia-smi`'s reading to a shared
  volume every 5 s; the server reads `/llm-status/gpu-temp` (`SEANIME_SUBTRANSLATE_GPU_TEMP_FILE`,
  `off` to disable). A reading older than 30 s doesn't count.

```yaml
services:
  seanime:
    volumes:
      - llm_status:/llm-status:ro
  llm-temp:                                  # the GPU temperature for the thermal guard
    image: ghcr.io/mostlygeek/llama-swap:v286-cuda-b13709-non-root   # any image with a shell; CDI adds nvidia-smi
    user: "1000:1000"                        # not root (the image's user; see the note below)
    restart: unless-stopped
    devices: ["nvidia.com/gpu=all"]
    entrypoint: ["sh", "-c", "while true; do nvidia-smi --query-gpu=temperature.gpu --format=csv,noheader,nounits > /status/gpu-temp.tmp && mv /status/gpu-temp.tmp /status/gpu-temp; sleep 5; done"]
    volumes:
      - llm_status:/status                   # the only writable place
    read_only: true
    tmpfs: ["/tmp"]
    cap_drop: ["ALL"]
    security_opt: ["no-new-privileges:true"]
volumes:
  llm_status:
```

The sidecar runs without root, without capabilities and with a read-only filesystem; it only
writes into `llm_status`, which the server mounts read-only. A new named volume belongs to root:
make it writable for the sidecar's user once, `docker run --rm -v <project>_llm_status:/s alpine
chown 1000:1000 /s` (use the user id the image runs as, `docker run --rm --entrypoint id <image>`).

Without a GPU, a fake model is available for development: `go run
./internal/modules/subtranslate/tools/fakellm` answers with Spanish-looking words, so the whole
flow can be tried; never use it on a real server.

## Settings

<img src="../images/web-subtitle-translation-settings.webp" alt="Settings → Translation on the web: status, connection and model" width="49%"/>
<img src="../images/web-subtitle-translation-settings-behaviour.webp" alt="Settings → Translation on the web: translation and playback options" width="49%"/>

Server (Settings → Translation; stored in `subtranslate.db`): on/off, server URL and API key,
model per preset, default variant (`es-419`), honorifics (kept), signs (simple), the TV's maximum
wait before playing (10 s), source language order (English, French, Portuguese, Italian, German,
Russian, Arabic, Chinese, then any other; Japanese last), prepare the next episode, airing queue,
timing correction, retention (never) and size cap (none), viewers translating at once (3), model
slots (1) and context per request (8192 tokens), reading whole files without a subtitle index (off), night window for the airing queue.

Environment variables override the saved values (and show as read-only in the web):
`SEANIME_SUBTRANSLATE_ENABLED`, `SEANIME_SUBTRANSLATE_URL`, `SEANIME_SUBTRANSLATE_API_KEY`,
`SEANIME_SUBTRANSLATE_RETENTION_DAYS`, `SEANIME_SUBTRANSLATE_MAX_SIZE_GB`,
`SEANIME_SUBTRANSLATE_MAX_LIVE_JOBS`, `SEANIME_SUBTRANSLATE_DEBUG_TEXT`.

Per profile there is **one** choice, in the TV player preferences: `autoTranslateSubtitles`
(on by default). Everything else (the variant, the quality preset, what parts not translated yet
show, timing correction, "prepare the next episode") is a server setting, so every profile gets
the same. Older clients that still send the retired keys (`translationTarget`,
`translationPreset`, `translationGapFallback`, `autoSyncSubtitles`, `prepareNextEpisode`) are not
refused: the keys are dropped, and the profiles database's migration 2 removes them from stored
preferences.

**Who can change the settings:** today any profile, through the web's Settings → Translation (the
owner is the only one using the web). Roles and permissions come later with the users system and
the separate admin dashboard (#101).

**Prepare the next episode** (#76) is playback's: at 50 % of an episode one release choice for
the next one (nothing is added to the debrid account then); at 85 % (or when you skip to the
credits) that release is added to the debrid service, cached or not, and only then does the
translation start preparing it; Next uses it. If the debrid account has no room (a rate limit, no
free slot, too many active torrents: TorBox Essential has 3 slots, 60 uncached torrents an hour
and 300 requests a minute), the preparation is skipped quietly: one log line, nothing for you,
and Next searches as usual. One preparation per profile at a time.
It is dropped when the anime, the profile or the language settings change, or after an hour.
The server setting "prepare the next episode" (Settings → Translation) switches it on or off, and
`SEANIME_PREPARE_NEXT_EPISODE=0` switches it off whatever the setting says. Translating that
episode ahead also needs the profile's automatic translation.

## How it works (server)

0. **The file.** A job belongs to a file: its debrid service, info hash and file id (the file's
   path only when there is no file id; an auto-selected start sends the path and a hand-picked
   one doesn't, which gave the same file two jobs before the database's version 2 rekeyed them).
1. **Decision.** The file's subtitle tracks come from the release's track probe cache, or from
   the file's header (≤ 2 MB). A complete Spanish track means nothing to do and no record. Else
   the best text track is chosen: complete before forced or signs, by language order, ASS before
   SRT, the default track, file order.
2. **Extraction.** The subtitle blocks are read from the debrid link with HTTP range requests
   guided by the file's index of subtitle blocks (the Matroska Cues): typically a few hundred KB
   in a few dozen requests, one at a time, at least a second apart, waiting on rate limits, with a
   fresh link when one expires. The part where you start comes first. Every source line is saved,
   so the job can finish without the TV or the debrid service. An ASS line is split by the track's own `[Events]`
   Format (a track with `Format: Layer, Start, End, Style, Text` used to be translated with its
   fields as text: "1,0,Predeterminado,..."), and the translated file always gets the standard
   Format line for its standard Dialogue lines. A translation finished before that fix from such a track (its saved
   source lines still start with `1,0,Default,`) is deleted the next time its file plays, and made
   again.
3. **Translation.** Chunks of lines go to the model with the lines before (and their
   translation) and a few after as context, the series' glossary and the variant's rules. Tags
   become placeholders the model must copy (`⟦1⟧`); the answer is forced into a JSON shape with
   exactly the same lines. Every line is checked (tags, language, length, numbers, names, notes,
   copied context, loops) and retried: hotter, in halves, one by one, without inner tags; a line
   that still fails shows the original semi-transparent. Times, order, styles and positions never
   change.
4. **Order.** One scheduler serves every job (A3.6/A3.11 of the plan): each viewer's urgent window
   (2 s before to 40 s after the position), then 180 s ahead, then a 600 s cushion, then the gaps;
   then started jobs nobody watches, the manual button, and preparing ahead. A seek makes the new
   place urgent and cancels in-flight chunks that no longer matter.
5. **Memory.** Translated lines go into a translation memory per series and variant: identical
   lines (catchphrases, "Huh?") skip the model, also across releases of the same episode. Names the
   model keeps unchanged grow the glossary; your entries (locked) always win.

Files: `<data>/subtranslate.db` and `<data>/subtranslate/results/<id>…` (source lines, translated
chunks, the finished `.ass`/`.srt`). Paths use random ids: no release or file names. Include them
in backups (they are small); the models' volume should not be backed up.

## API for the TV

All routes need a profile (`/api/v1/subtranslate/…`):

| Method | Route | Use |
|---|---|---|
| GET | `/status?provider=&infoHash=&fileId=&filePath=` | the state of a file without starting anything |
| POST | `/jobs` | "Translate now" (`409 HAS_SPANISH`, `422 NO_SOURCE`, `503 OFFLINE`) |
| GET | `/jobs/:id` | a job's state for this device (progress, ETA, translated ranges, ahead, seq, track) |
| GET | `/jobs/:id/lines?since=<seq>&gap=source\|none` | the generated track's lines changed after seq (track number 90001; `pending` = the original shown semi-transparent, replaced by `readOrder`) |
| GET | `/jobs/:id/file` | the `.ass`/`.srt` file |
| POST | `/jobs/:id/position` | `{position, paused}` on a seek or pause |
| POST | `/jobs/:id/retry`, `/jobs/:id/cancel`; DELETE `/jobs/:id` | manage |
| GET/PATCH | `/settings`; GET `/info`; POST `/test` | server settings and state |
| GET/PUT | `/glossary/:mediaId` | glossary (0: global) |
| GET | `/airing`; POST `/airing/:id/check`, `/airing/:id/cancel` | airing queue |

The `external-player-open-url` payload carries `subtitleTranslation` (the same object as
`/jobs/:id`, with `maxWaitSec`, `autoTranslate` and `gapFallback`), so the TV knows at once. The
web player never gets that payload (its stream plays through the server's built-in player), so
after its stream starts (played as it is, or converted by the server) the server sends it
`native-player-subtitle-translation` (`mediaId`,
`episodeNumber` and the same `subtitleTranslation`), only to that device; the episode lets the
player ignore a late answer for an earlier one. Then it asks `/jobs/:id/lines?since=<seq>` when a
`subtitle-translation` or `subtitle-translation-chunk` event says there is something newer (and
checks `/jobs/:id` every 20 s while the job runs, in case an event was missed), and posts
`/jobs/:id/position` on a seek or a pause. A job that is gone (deleted: `404`) is not asked
again. The state is sent only while that stream lasts: when the device starts another stream (or
stops), the request for the old one is cancelled, nothing is sent for it, and the device doesn't
watch its job again; the module's own work on the "stream ready" event is cancelled the same way
by the device's next stream or by its leaving the player, and so is its work when an OCR track
of image subtitles becomes ready (an OCR track of a file the device no longer plays, finishing
late, is ignored). Two requests for the same file at once read its header once. Torrent
streams and local files have no translation. The
websocket events `subtitle-translation` (status, at most every 2 s) and
`subtitle-translation-chunk` (new lines) go only to the devices watching the job now: a device
that left the player, or started another file (it watches one file at a time), gets no more of
them, not even one prepared just before it switched (each send checks it still watches the job;
the job still finishes in the background); a device that missed them asks
`/lines?since=<last seq>`.

## Limits and what is not there yet

- Image subtitles (PGS, VobSub) can't be translated (that needs OCR).
- Fonts without Spanish characters (ñ, ¿, á) are not replaced yet.
- The server never downloads models (the maintainer's decision): see "Getting the model".
- The TV app's part (the track, the chip, the waiting screen, the settings) comes in a separate
  pull request of the TV app.
