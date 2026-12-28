# Self-hosting Garceslab Anime with an LG webOS TV
<!-- summary: The example compose file and the services it starts (server, optional translation model and GPU thermometer), server password, installing the TV app, first run, profiles, PINs, optional AniList import, troubleshooting -->

This guide sets up the Garceslab Anime server with Docker Compose, installs the TV app on an LG
TV with **webOS 23** (other webOS versions from 6.0 should work but are not tested), and walks
through the first run: profiles, PINs and the optional AniList import.

> **Not original work.** Garceslab Anime is derived from Seanime (server and web interface,
> © 5rahim and contributors) and Seanime Tenji (TV app, © AlkindiX and contributors, based on
> Seanime Tenji by 5rahim). This code is not our property: their authors keep their copyright,
> and this project only adds modifications under the same GPL-3.0 license. See
> [Credits & License](../../README.md#credits--license).

> [!IMPORTANT]
> Garceslab Anime does not provide, host or distribute any media content. You run everything on
> your own hardware and are responsible for obtaining media legally.

<img src="../images/web-whos-watching.webp" alt="Who's watching? in the web interface" width="700"/>

## What you need

- A computer that stays on (a mini PC, a NAS, a home server) with **Docker** and the
  **Docker Compose** plugin. Linux on x86-64 is what is tested.
- An **LG TV with webOS** on the same network, and an LG developer account (free) to turn on
  Developer Mode.
- A computer to install the TV app from (Windows, macOS or Linux).
- Optional: a TorBox (debrid) account, extensions for torrent or online providers, a folder with
  your own anime files.

## 1. Install the server with Docker Compose

The repository has a ready-to-copy example, [deploy/compose.example.yaml](../../deploy/compose.example.yaml),
with the same hardening as the owner's server. Every part is explained in comments inside the file.
Take the file from the same release tag as the version you run (the
[releases page](https://github.com/YTvictorworld/garceslab-anime-server/releases) lists them), save
it in a folder of your own as `compose.yaml`, and set that version in it (`v1.3.0` in the example):

```sh
VERSION=v1.3.0   # the release you want
mkdir garceslab-anime && cd garceslab-anime
curl -fLo compose.yaml "https://raw.githubusercontent.com/YTvictorworld/garceslab-anime-server/$VERSION/deploy/compose.example.yaml"
sed -i "s/v1\.3\.0/$VERSION/g" compose.yaml
```

### The services it starts

| Service | What it does | Needed? |
|---|---|---|
| `garceslab-anime` | The server and the web interface, on port 43211 | Always |
| `llm` | The language model server (llama-swap with llama.cpp) that translates subtitles into Spanish when a file has none; loads the model only when there is something to translate and unloads it after 5 idle minutes | Optional (automatic translation, NVIDIA card) |
| `llm-temp` | Writes the graphics card's temperature every 5 seconds, so translation pauses when the machine runs hot | Optional (goes with `llm`) |

The two optional services belong to the `translation` profile, so a plain `docker compose up -d`
starts only the server. `docker compose --profile translation up -d` starts the whole stack; to
make that the default, put the line `COMPOSE_PROFILES=translation` in a file named `.env` next to
`compose.yaml`.

### What each part of the file does

- **Getting the server.** The file uses the prebuilt image from GHCR,
  `ghcr.io/ytvictorworld/garceslab-anime-server:<version>`. If you prefer to build it yourself,
  comment out `image:` and uncomment the `build:` block: Docker builds the same release tag
  straight from this repository, with no clone.
- **Settings.** `SEANIME_SERVER_HOST` and `SEANIME_SERVER_PORT` make the server listen on port
  43211 inside the container, and `SEANIME_PROFILES_ENFORCE` makes every client choose a profile
  first. All variables are in [Configuration](configuration.md).
- **Data.** Settings, `profiles.db` and caches live in the `garceslab_anime_data` volume, under
  `/home/seanime/.config/Seanime`. Back up that volume to keep your profiles and lists. Your own
  anime folder can be added read-only (the commented `/anime` line).
- **Hardening.** The container's filesystem is read-only (`read_only: true`), it has no Linux
  capabilities (`cap_drop: ALL`) and can't gain privileges (`no-new-privileges`); it runs as an
  unprivileged user. The only writable places are the data volume and `/tmp`.
- **`/tmp` (8 GB in memory).** Streams are buffered there (about 1.2 GB per episode being
  watched), and so are converted video segments (at most 4 GB for all). 8 GB covers three
  viewers; it takes RAM only as it fills.

Start it:

```sh
docker compose up -d
docker compose logs -f garceslab-anime   # Ctrl+C to stop following the logs
```

To update later: change the version in `compose.yaml`, then `docker compose pull && docker
compose up -d` (or `docker compose up -d --build` if you build it). The server never updates
itself.

### Optional: an NVIDIA graphics card

The image's video converter can use an NVIDIA graphics card. It gives browsers lower qualities
(1080p, 720p, 480p, Auto) for watching away from home; without a card the server works the same,
only without those qualities. The host needs the NVIDIA driver 520.56.06 or newer and the
**NVIDIA Container Toolkit** with CDI: on NixOS `hardware.nvidia-container-toolkit.enable = true;`,
on other distributions `sudo nvidia-ctk cdi generate --output=/etc/cdi/nvidia.yaml`.

In `compose.yaml`, uncomment the server's `devices:` block (`nvidia.com/gpu=all`) and the
`NVIDIA_DRIVER_CAPABILITIES: "compute,video,utility"` line. `video` gives the container the
card's encoder and decoder (the conversion), `compute` gives it CUDA (resizing on the card; the
translation model uses CUDA too, in its own container), and `utility` gives it `nvidia-smi` for
the card's memory, usage and temperature readings. How to check it, the limit of simultaneous
conversions and the heat limits are in [Video conversion and subtitle recognition](video-conversion.md).

### Optional: automatic Spanish subtitles

A language model on your own server translates subtitles into Spanish when a file has none;
nothing is sent to an outside service. It needs an NVIDIA card (4 GB is enough). The steps are
in the comments above the `llm` service; in short:

1. Make the model file `Qwen3-4B-Instruct-2507-IQ4_XS.gguf` once, as described in
   [Getting the model](../features/subtitle-translation.md#getting-the-model-once-by-hand).
2. Copy [deploy/llm/llama-swap.yaml](../../deploy/llm/llama-swap.yaml) (from the same tag) into
   an `llm/` folder next to `compose.yaml` **before** the first `--profile translation` command:
   if the file is missing, Docker creates an empty directory in its place. It tells llama-swap
   which model to load and to unload it after 5 idle minutes (`ttl: 300`). On a laptop card, also
   build `llm/libblocksync.so` and uncomment its line
   ([why](../features/subtitle-translation.md#heat-the-cuda-busy-wait-required-on-laptop-gpus)).
   On a desktop card you can skip the shim: then the log shows a harmless "cannot be preloaded
   ... ignored" warning, or delete the `env:` and `LD_PRELOAD` lines from `llama-swap.yaml`.
3. `docker compose --profile translation create`, then copy the model into the `llm_models`
   volume and make the `llm_status` volume writable for the temperature sidecar (the two
   commands are in the file).
4. Uncomment `SEANIME_SUBTRANSLATE_ENABLED`, `SEANIME_SUBTRANSLATE_URL` and the server's
   `llm_status` line, then `docker compose --profile translation up -d`.
5. In the web interface, **Settings → Translation → Test connection**.

The `llm-temp` sidecar runs without root, without capabilities and with a read-only filesystem;
it only writes the temperature into the `llm_status` volume, which the server reads read-only.
Its healthcheck says healthy while that reading is less than 30 seconds old. Everything about
the feature (settings, limits, privacy) is in [Automatic Spanish subtitles](../features/subtitle-translation.md).

### Set a server password

Open `http://<server-address>:43211` in a browser on your network, go to **Settings → Server**
and set a **server password**. The TV app needs it: the server only accepts the TV's live
connection when a password is set, and the password is what keeps other devices on your
network out.

## 2. Install the TV app

The TV app is a `.ipk` package, published on the
[releases page of garceslab-anime-tv](https://github.com/YTvictorworld/garceslab-anime-tv/releases)
together with a `SHA256SUMS.txt` file (to build it yourself instead, see the TV repository's
[docs/building-webos.md](https://github.com/YTvictorworld/garceslab-anime-tv/blob/main/docs/building-webos.md)).
Download both and check the package:

```sh
sha256sum -c SHA256SUMS.txt
```

Then:

1. On the TV, install LG's **Developer Mode** app from the LG Content Store, sign in with your LG
   developer account and turn Developer Mode on. The TV restarts. Developer Mode expires after a
   while unless you extend it from the same app.
2. On your computer, install the package with either tool:
   - [webOS Dev Manager](https://github.com/webosbrew/dev-manager-desktop): add the TV (with the
     passphrase shown in the Developer Mode app), then **Apps → Install** and pick the `.ipk`.
   - The [webOS CLI](https://webostv.developer.lge.com/develop/tools/cli-installation):
     ```sh
     npm install -g @webos-tools/cli
     ares-setup-device                                 # add the TV once
     ares-install --device tv garceslab-anime-tv.ipk   # the file you downloaded
     ```
3. Open **Garceslab Anime** from the TV's app list.

If the upload fails even though the TV is reachable, see "If the upload fails" in the
[TV app's README](https://github.com/YTvictorworld/garceslab-anime-tv#install-on-an-lg-tv).

## 3. First run

### Connect the TV to the server

The first screen asks for the server address and password. Enter the address with the port,
for example `http://192.0.2.10:43211` (use your server's address), and the password you set.

### Create the first profile

When the server has no profiles yet, both the web interface and the TV start with
**Create your profile**:

1. Enter a name (on the TV, with the on-screen keyboard and the remote).
2. Choose an avatar. All avatars are bundled with the server and are free-licensed artwork
   (CC0 or CC BY with credit); there are no uploads.
3. Optionally add a **PIN** and import an AniList list (see below).

<img src="../images/tv-create-profile.webp" alt="Choosing an avatar while creating a profile on the TV" width="800"/>

### Who's watching?

Every time the app starts (a cold launch on the TV, every page load on the web) it asks
**Who's watching?**. Nothing is remembered between launches, so each person picks their own
profile. Each profile has its own list, "Continue watching", watch history, settings and
**player preferences**: subtitle and audio languages, subtitle size, autoplay and "next
episode", skipping openings and endings, and so on. Player preferences follow the profile:
change them on the TV and the next time that profile is chosen on the TV they are the same.
The subtitle and audio languages, "Skip filler and recaps" and the time zone are the same on
the TV and the web; the rest (subtitle size and style, volume, speed...) is kept per device, and
the web interface keeps its own set per profile.

Manage profiles from the web interface in **Settings → Profiles**: add, rename, change the
avatar or colour, set or remove a PIN, export and import, and restore a deleted profile from
the trash within 30 days. **Recent changes** on that page lists who created, renamed, deleted,
restored, imported into or exported which profile, and who changed a PIN, and when.

<img src="../images/web-settings-profiles.webp" alt="Settings → Profiles with Recent changes" width="800"/>

### PINs

A PIN (4 to 6 digits) is optional. It stops someone from entering your profile by mistake;
after 5 wrong tries the profile is locked for 5 minutes. It is **not** a security
barrier: there are no admin roles, so anyone who can use the server can remove a PIN or delete
a profile from **Settings → Profiles** (and that action shows in **Recent changes**). The
server password is what protects the server.

### AniList is optional

No profile needs an AniList account. AniList is used anonymously for public data (titles,
covers, search, airing schedules), and each profile's list is stored locally on your server.
If you already have an AniList list, you can copy it into a profile once:

- **By user name**: the public list of any AniList user, from "Create your profile" (web or TV)
  or later from **Settings → Profiles → Import**.
- **From a file**: a profile export (JSON) made by Garceslab Anime.

After an import the list lives on your server; nothing is sent back to AniList.

## 4. Watching

Browse on the TV with the remote (D-pad, OK, Back, media keys or the Magic Remote pointer). With
a TorBox account set in **Settings → Debrid** on the web interface, streams are played by the
TV's own player. Local files from your library play too; files the TV cannot decode need
transcoding turned on in **Settings → Media streaming**. See the TV app's
[docs](https://github.com/YTvictorworld/garceslab-anime-tv/tree/main/docs) for direct play,
supported formats and remote shortcuts. Up to three devices can watch at once; **Settings →
Profiles → Now watching** on the web shows who and can stop a session (see
[phase2-direct-play.md](../features/phase2-direct-play.md)).

## Troubleshooting

- **The TV says the server turns it away**: set a server password (step 1) and enter it on the
  TV.
- **"Choose a profile" errors after an update**: open the app again and pick your profile;
  sessions last at most 24 hours.
- **The TV can't reach the server**: check that both are on the same network, that port 43211
  is open on the server's firewall, and use the server's IP address rather than a name the TV
  cannot resolve.
- **Logs**: `docker compose logs garceslab-anime`.
