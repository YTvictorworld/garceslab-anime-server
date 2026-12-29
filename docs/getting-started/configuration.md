# Configuration
<!-- summary: Every environment variable Garceslab Anime adds, with defaults -->

Garceslab Anime is configured like Seanime (the web settings and `config.toml` in the data
directory). The features it adds read these **environment variables**; set them in the
`environment:` block of your `compose.yaml` (see [self-hosting-webos.md](self-hosting-webos.md)).

| Variable | Default | What it does | More |
|---|---|---|---|
| `SEANIME_SERVER_HOST` / `SEANIME_SERVER_PORT` | from `config.toml` | Address and port to listen on (use `0.0.0.0` in Docker) | Seanime |
| `SEANIME_PROFILES_ENFORCE` | `false` | `true`: every client must choose a profile before reading or changing user data (`401 PROFILE_REQUIRED` otherwise). Recommended | [profiles.md](../features/profiles.md) |
| `SEANIME_MAX_VIEWERS` | `3` | Viewing slots: direct-play sessions plus the relayed lane | [phase2-direct-play.md](../features/phase2-direct-play.md) |
| `SEANIME_VIEWER_IDLE_TIMEOUT` | `15m` | A viewer session without requests from its device ends | [phase2-direct-play.md](../features/phase2-direct-play.md) |
| `SEANIME_VIEWER_DISCONNECT_GRACE` | `45s` | How long a closed websocket keeps its slot | [phase2-direct-play.md](../features/phase2-direct-play.md) |
| `SEANIME_AUTOSELECT_PROBE_TOP` | `4` | How many cached debrid candidates auto-select may probe for subtitle languages (`0` turns it off, at most 10) | [subtitle-autoselect.md](../features/subtitle-autoselect.md) |
| `SEANIME_AUTOSELECT_LANGUAGE_WAIT` | `3m` | With the profile's "Wait for the release with my language": how long a debrid stream waits for an uncached release with the subtitle language before starting the cached fallback (at most `15m`) | [subtitle-autoselect.md](../features/subtitle-autoselect.md#releases-that-arent-ready-yet) |
| `SEANIME_TITLE_INDEX_DISABLED` | `false` | `true`: don't download the title index; search suggestions use AniList only | [title-search.md](../features/title-search.md) |
| `SEANIME_EPISODE_TAGS_DISABLED` | `false` | `true`: no CANON / FILLER / RECAP tags | [episode-tags.md](../features/episode-tags.md) |
| `SEANIME_EPISODE_TAGS_PROVIDERS` | `tenrai,jikan-edge,jikan` | Episode tag APIs and their order; `jikan4=<url>` or `edge=<url>` adds another instance | [episode-tags.md](../features/episode-tags.md) |
| `SEANIME_TV_UPDATER_URL` | — | URL of an optional TV app updater (e.g. `http://tv-updater:8095`); wins over the URL saved in Settings → TV updates | [tv-updates.md](../features/tv-updates.md) |
| `NVIDIA_DRIVER_CAPABILITIES` | — | `compute,video,utility` when the container gets an NVIDIA card (lower qualities in the browser) | [video-conversion.md](video-conversion.md) |
| `GARCESLAB_VIDEO_ENCODER` | — | `x264`: convert video on the CPU instead of the GPU. Development machines and CI only, never on the server | [video-conversion.md](video-conversion.md) |
| `SEANIME_TV_UPDATER_TOKEN` / `SEANIME_TV_UPDATER_TOKEN_FILE` | — | The updater's shared token, or a file with it; wins over the saved token. Never returned to clients | [tv-updates.md](../features/tv-updates.md) |

The server password is set in the web settings or in `config.toml`:

```toml
[server]
password = "your password"
```

Data written by these features lives in the data directory
(`/home/seanime/.config/Seanime` in the container): `profiles.db`, `title-index/`,
`episode-tags/`, `track-probe/`, `playback-ocr/` (the text of image subtitles) and
`tv-updates.json`, and `client-identity.secret` (the key that signs each device's and browser tab's
identity, so they keep it across restarts; keep it private, permissions 0600; each proof it signs
lasts 24 hours and is renewed with every answer). Deleting `client-identity.secret` revokes every
identity proof at once: all devices and tabs get new ids. Back up the volume to keep the profiles. The limit of simultaneous video
conversions and the heat limits are web settings ([video-conversion.md](video-conversion.md)).
