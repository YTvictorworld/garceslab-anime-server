# Dependencies and updates
<!-- summary: Dependabot updates, the chromedp v0.24 migration of the extensions' `ChromeDP` API with its tests, the image's pinned jellyfin-ffmpeg (NVIDIA driver needs) and Tesseract OCR packages -->

Go modules (`go.mod`), the web interface's npm packages (`seanime-web/package.json`), GitHub
Actions and the Docker base images are kept up to date by Dependabot
([`.github/dependabot.yml`](../../.github/dependabot.yml)), once a week:

- Minor and patch updates of each ecosystem come grouped in one pull request
  (`go-minor-patch`, `npm-minor-patch`). Major updates come one per pull request.
- A Dependabot pull request follows the same rules as any other (CI green, see
  [CONTRIBUTING.md](../../CONTRIBUTING.md)). When an update needs code changes, it gets an issue
  and a pull request of its own that carries the update and the changes, and the Dependabot
  pull request is closed as superseded.
- Dependabot doesn't see the image's ffmpeg package: it is pinned by hand, see
  [jellyfin-ffmpeg](#jellyfin-ffmpeg-the-images-ffmpeg) below.
- Dependabot's titles (`chore(deps): bump …`) are already Conventional Commits, which the
  *PR ready* check requires because the title becomes the squash commit on `main`
  ([Merging](../../CONTRIBUTING.md#merging-squash-only)).
- Go modules below 1.0 (`v0.x`) can break their API in a "minor" update, so the minor group
  can need code changes too. chromedp is the example below.

## chromedp (browser automation for extensions)

[chromedp](https://github.com/chromedp/chromedp) drives a headless Chrome/Chromium. Only the
extension (goja plugin) API uses it: the `ChromeDP` global that extensions call, in
[`internal/modules/extensions/application/gojabindings/chromedp.go`](../../internal/modules/extensions/application/gojabindings/chromedp.go)
(was `internal/goja/goja_bindings` until refactor step S-18b (c)).
The server itself never starts a browser. An extension that uses `ChromeDP` needs Chrome or
Chromium on the machine that runs the server. The Docker image doesn't include one.

### v0.16 to v0.24 (2026-11)

chromedp v0.24.0 (with `github.com/chromedp/cdproto` v0.160.8) rewrote its Go API
(chromedp's own migration guide, `MIGRATION.md` in its repository, lists every change):

| v0.16 | v0.24 |
|---|---|
| `chromedp.Run(ctx, actions...) error`, values through pointers (`InnerHTML(sel, &html)`) | `Run[T](ctx, Action[T]) (T, error)` returns the value; `Do(ctx, steps...)` for actions without one |
| `chromedp.Run(ctx)` starts the browser | `chromedp.Do(ctx)` |
| `AttributeValue(sel, name, &value, &ok)` | `AttributeValue(sel, name)` returns `{Value, Exists}` |
| `Evaluate(expr, &result)` | `Evaluate[any](expr)` (null and undefined still give `nil`, no error) |
| `ListenTarget(ctx, fn)` | `Listen(ctx, fn) error` (same typed event structs) |
| `cdp.ExecutorFromContext(ctx).Execute(...)` | the action's `*chromedp.Target` has `Call(ctx, method, params, res)` |
| Chrome connected over a websocket on a random port | over a pipe (`--remote-debugging-pipe`), no port opened |

The bindings were moved to the new API. **What extensions see is unchanged**: the same
`ChromeDP.newBrowser / scrape / screenshot / evaluate` functions, the same 17 methods on a
browser object (`navigate`, `waitVisible`, `waitReady`, `click`, `sendKeys`, `evaluate`,
`innerHTML`, `outerHTML`, `text`, `attribute`, `screenshot`, `fullScreenshot`, `sleep`,
`close`, `listenBrowser`, `listenTarget`, `executeCDP`), the same arguments, argument-error
messages and result values (strings, `null` for a missing attribute, PNG bytes for screenshots,
`{method, params}` events with the protocol's field names, plain objects from `executeCDP`).
Two small differences that extensions can't rely on anyway: Chrome is reached through a pipe
instead of a local port, and `listenTarget`/`listenBrowser` log a warning (instead of doing
nothing) if they can't reach the browser. Error messages that come from chromedp or Chrome
(timeouts, page load errors) can be worded differently.

### Tests

- `chromedp_surface_test.go` runs in CI without a browser. It locks the binding surface (the
  names of the `ChromeDP` functions and of the browser methods; change that list only with a
  note for extension authors), the argument errors, the event names and `params` of typed
  cdproto events, the decoding of `executeCDP` results and the order of the one-shot steps.
- `chromedp_test.go`, `chromedp_browser_test.go` and `chromedp_values_test.go` start a real
  browser and are skipped unless you ask for them, either with `GARCESLAB_CHROMEDP_TESTS=1`
  (only these tests) or with `flags.enable_live_tests = true` in `test/config.toml` (all live
  tests):

  ```sh
  # Chrome or Chromium in PATH (chromium, google-chrome, ...)
  GARCESLAB_CHROMEDP_TESTS=1 go test -run 'ChromeDP|BrowserAPI' ./internal/modules/extensions/application/gojabindings/
  ```

  In a container, Chromium needs `--no-sandbox`: put a small `chromium` wrapper that runs
  `/usr/bin/chromium --no-sandbox "$@"` first in `PATH`, and give the container
  `--shm-size=1g`.

## jellyfin-ffmpeg (the image's ffmpeg)

The server image runs on `debian:trixie-slim` with
[jellyfin-ffmpeg](https://github.com/jellyfin/jellyfin-ffmpeg) instead of Alpine's ffmpeg, so
that the video converter can use an NVIDIA GPU (NVENC to encode, NVDEC to decode, `scale_cuda`
to resize; plan of #100, step 11). NVIDIA's driver libraries are glibc libraries: the NVIDIA
Container Toolkit mounts them into the container when it is given the GPU, and they don't load
in Alpine. Installed in `/usr/lib/jellyfin-ffmpeg/`; `/usr/bin/ffmpeg` and `/usr/bin/ffprobe`
link to it, the paths the Alpine image had, so the server's default (`ffmpeg`/`ffprobe` from
`PATH`) and a path saved in the settings keep working.

**Pinned version: 8.1.3-2** (`jellyfin-ffmpeg8_8.1.3-2-trixie_<arch>.deb`), by version and
sha256 per architecture in the `Dockerfile` (`JELLYFIN_FFMPEG_*` build arguments).

**Why this version: the NVENC API it asks the driver for.** An ffmpeg build asks the driver for
the NVENC API version of the `nv-codec-headers` it was compiled with, and refuses to encode if
the driver offers less: the mini PC's NVIDIA driver 595.71.05 offers NVENC API 13.0, and builds
against 13.1 headers fail there with "Driver does not support the required nvenc API version.
Required: 13.1 Found: 13.0". jellyfin-ffmpeg 8.1.3-2's Debian packages are built against
**nv-codec-headers n12.0.16.1** (`git clone -b n12.0.16.1` in the release's `docker-build.sh`,
the script that builds the `.deb` files): NVENC API **12.0**, minimum driver **520.56.06** on
Linux (the headers' `README`). The binary agrees: `ffmpeg -h encoder=h264_nvenc` has none of the
options ffmpeg only compiles with newer headers (`split_encode_mode` needs 12.1; `unidir_b`,
`tf_level`, `lookahead_level` need 12.2). So it opens NVENC on driver 595, and on any driver
from 520.56.06 on.

**Updating the pin:**

1. In the new release's `docker-build.sh` (the `FFNVCODEC` part), read the `nv-codec-headers`
   tag. Its `include/ffnvcodec/nvEncodeAPI.h` gives `NVENCAPI_MAJOR_VERSION`/`MINOR_VERSION`;
   it must not be above what the GPU machine's driver offers (13.0 for driver 595; 13.1 needs
   driver 610 or newer). The portable builds (`builder/scripts.d/50-ffnvcodec.sh`) are not the
   `.deb` files.
2. Change the version and both sha256 in the `Dockerfile` (the release page lists each
   asset's sha256). The package must be the build for the image's Debian release (`trixie`).
3. `docker build` and `scripts/image-smoke.sh <image>`, which CI's Docker job also runs.
4. On the GPU machine, open NVENC with the image (below).

**Checking it on the GPU machine.** CI and development machines have no GPU, so `h264_nvenc`
is only *listed* there. On the machine with the NVIDIA GPU and the NVIDIA Container Toolkit
(CDI), this encodes 1080p to 720p on the GPU, then decodes a 10-bit HEVC file with NVDEC and
encodes it again, the same steps as the converter:

```sh
docker run --rm --device nvidia.com/gpu=all -e NVIDIA_DRIVER_CAPABILITIES=compute,video,utility \
  --entrypoint sh garceslab-anime-server:<tag> -c '
  nvidia-smi --query-gpu=name,driver_version,memory.free --format=csv,noheader || true
  ffmpeg -hide_banner -loglevel error -init_hw_device cuda=gpu -filter_hw_device gpu \
    -f lavfi -i testsrc2=s=1920x1080:r=24:d=5 -vf format=nv12,hwupload,scale_cuda=1280:720 \
    -c:v h264_nvenc -preset p4 -rc vbr -b:v 3M -f null - &&
  ffmpeg -hide_banner -loglevel error -f lavfi -i testsrc2=s=1920x1080:r=24:d=3 \
    -c:v hevc_nvenc -profile:v main10 -pix_fmt p010le /tmp/hevc10.mkv &&
  ffmpeg -hide_banner -loglevel error -hwaccel cuda -hwaccel_output_format cuda -i /tmp/hevc10.mkv \
    -vf scale_cuda=1280:720:format=nv12 -c:v h264_nvenc -preset p4 -b:v 3M -f null - &&
  echo "NVENC and NVDEC work"'
```

It prints `NVENC and NVDEC work`, or ffmpeg's error ("Required: x.y Found: x.y" means the
driver is older than the build's headers; "Cannot load libcuda.so.1" means the container
didn't get the GPU).

**Other details:**

- On arm64 the package has no NVIDIA support (jellyfin-ffmpeg builds it for amd64 only); the
  smoke test skips those checks there.
- The image is larger than the Alpine one: 447 MB instead of 230 MB (measured with
  `docker image inspect`, 2026-12), most of it jellyfin-ffmpeg (224 MB installed) and its
  libraries; 519 MB with Tesseract (below).
- `NVIDIA_DRIVER_CAPABILITIES=compute,video,utility` is set in the image: what the toolkit
  mounts when the container is given the GPU (`video` for NVENC/NVDEC, `compute` for
  `scale_cuda`, `utility` for `nvidia-smi`). The image gets no GPU by default.

## Tesseract (the image's OCR)

Since #100 step 15 the image has **Tesseract 5** for the OCR of image subtitles
([Watching any stream: the plan](../features/transcoder-implementation.md#5-ocr-of-image-subtitles)):
Debian's `tesseract-ocr` and the language data `tesseract-ocr-eng`, `-fra` and `-spa`, the
plan's three OCR languages.

- **Pinned** in the Dockerfile: `TESSERACT_VERSION=5.5.0-1+b1` and `TESSDATA_VERSION=1:4.1.0-2`
  (trixie's versions). When a Debian point release replaces one, the build fails on the pin:
  move it to the new version.
- **Size:** +72 MB (447 → 519 MB, `docker image inspect`, 2026-12). Most of it is `libicu76`
  (37 MB installed), which `libtesseract5` needs; the language data are small (eng 4 MB, fra
  1.1 MB, spa 2.2 MB). The orientation/script data (`osd.traineddata`, 10 MB, a dependency of
  `tesseract-ocr`) is removed after the install: the OCR never asks for page orientation.
- **Checked** by `scripts/image-smoke.sh`: `tesseract --version`, the three languages in
  `--list-langs`, and a real recognition (the image's ffmpeg draws "OCR 42", Tesseract must read
  it back).
