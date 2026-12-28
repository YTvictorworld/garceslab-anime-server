// Garceslab Anime (#100, plan §8.2 and §9.1): what this browser plays as it is, sent with a debrid
// stream start ("playbackType": "browser") so the server chooses how the episode plays here:
// directly, repackaged, with its audio converted, or converted to a lower quality.
//
// MediaCapabilities.decodingInfo (type "media-source", what hls.js plays through) for H.264 High
// 8-bit and High 10, HEVC Main and Main 10, AV1, and AAC, Opus, FLAC, AC-3 and E-AC-3 in stereo
// and 5.1; canPlayType as the fallback. Only "supported and smooth" counts. A browser that opens
// Matroska itself (Chrome and Firefox) is also asked about each codec inside Matroska, as PR 1's
// check does, since the server plays such a file directly: Firefox decodes FLAC in MP4 but not
// in Matroska. The profile is kept for a day per browser.
//
// Pure functions with the browser's answers passed in (client-profile.test.ts).

import type { DebridClient_ClientProfileBody } from "@/api/generated/types"
import type { CanPlayTypeAnswer } from "./browser-playback"

/** What the profile needs from the browser. */
export type ProfileMediaEnv = {
    canPlayType: (type: string) => CanPlayTypeAnswer
    /** navigator.mediaCapabilities.decodingInfo, when the browser has it. */
    decodingInfo?: (config: MediaDecodingConfiguration) => Promise<{ supported: boolean, smooth?: boolean }>
    /** Chromium browsers open Matroska files through their WebM reader, even when they don't say so. */
    isChromium: boolean
    /** HTMLMediaElement.audioTracks exists: the browser switches audio tracks itself (Safari). */
    canSwitchAudioTracks: boolean
    /** hls.js can play here (Media Source Extensions). */
    mseHls: boolean
    /** The last measured speed of the connection to this server, in kbit/s (0: unknown). */
    bandwidthKbps: number
}

type VideoProbe = { codec: string, profile: string, bitDepth: number, mime: string }
type AudioProbe = { codec: string, mime: string }

// The codec strings asked about. HEVC Main 10 and High 10 are asked separately: a browser often
// decodes 8-bit only.
const videoProbes: VideoProbe[] = [
    { codec: "h264", profile: "baseline", bitDepth: 8, mime: "avc1.42E01E" },
    { codec: "h264", profile: "main", bitDepth: 8, mime: "avc1.4D401F" },
    { codec: "h264", profile: "high", bitDepth: 8, mime: "avc1.640028" },
    { codec: "h264", profile: "high10", bitDepth: 10, mime: "avc1.6E0028" },
    { codec: "hevc", profile: "main", bitDepth: 8, mime: "hvc1.1.6.L120.90" },
    { codec: "hevc", profile: "main10", bitDepth: 10, mime: "hvc1.2.4.L120.90" },
    { codec: "av1", profile: "main", bitDepth: 8, mime: "av01.0.08M.08" },
    { codec: "av1", profile: "main", bitDepth: 10, mime: "av01.0.08M.10" },
]

const audioProbes: AudioProbe[] = [
    { codec: "aac", mime: "mp4a.40.2" },
    { codec: "opus", mime: "opus" },
    { codec: "flac", mime: "flac" },
    { codec: "ac3", mime: "ac-3" },
    { codec: "eac3", mime: "ec-3" },
    { codec: "mp3", mime: "mp4a.6B" },
]

async function decodes(env: ProfileMediaEnv, config: MediaDecodingConfiguration, mp4Type: string, trustCanPlayType: boolean): Promise<boolean> {
    if (env.decodingInfo) {
        try {
            const info = await env.decodingInfo(config)
            // Only "supported and smooth" counts (a browser decoding in software too slowly says
            // supported but not smooth).
            return !!info?.supported && info.smooth !== false
        }
        catch {
            // fall through to canPlayType
        }
    }
    return trustCanPlayType && env.canPlayType(mp4Type) === "probably"
}

function opensMatroskaItself(env: ProfileMediaEnv): boolean {
    return env.canPlayType("video/x-matroska") !== "" || env.canPlayType("video/matroska") !== ""
}

function matroskaSays(env: ProfileMediaEnv, mime: string, kind: "video" | "audio"): boolean {
    const types = kind === "video"
        ? [`video/x-matroska; codecs="${mime}"`, `video/matroska; codecs="${mime}"`]
        : [`audio/x-matroska; codecs="${mime}"`, `video/x-matroska; codecs="${mime}"`, `audio/matroska; codecs="${mime}"`]
    return types.some(t => env.canPlayType(t) === "probably")
}

/** Builds this browser's capability profile from its answers. */
export async function buildClientProfile(env: ProfileMediaEnv): Promise<DebridClient_ClientProfileBody> {
    const nativeMatroska = opensMatroskaItself(env)
    const containers: string[] = []
    if (nativeMatroska || env.isChromium) containers.push("mkv")
    if (env.canPlayType("video/mp4") !== "") containers.push("mp4")
    if (env.canPlayType("video/webm") !== "") containers.push("webm")
    const nativeHls = env.canPlayType("application/vnd.apple.mpegurl") !== ""
    if (env.mseHls || nativeHls) containers.push("hls-ts")

    // Each codec counts when the browser decodes it for the server's HLS (media-source) and,
    // when it opens Matroska itself, inside Matroska too (the server may play the file directly).
    const inMatroska = (mime: string, kind: "video" | "audio") => !nativeMatroska || matroskaSays(env, mime, kind)

    const video = new Map<string, { codec: string, maxBitDepth: number, profiles: string[] }>()
    for (const probe of videoProbes) {
        const type = `video/mp4; codecs="${probe.mime}"`
        const ok = await decodes(env, {
            type: "media-source",
            video: { contentType: type, width: 1920, height: 1080, bitrate: 8_000_000, framerate: 24 },
        }, type, true)
        if (!ok || !inMatroska(probe.mime, "video")) continue
        const entry = video.get(probe.codec) ?? { codec: probe.codec, maxBitDepth: 8, profiles: [] }
        entry.maxBitDepth = Math.max(entry.maxBitDepth, probe.bitDepth)
        if (!entry.profiles.includes(probe.profile)) entry.profiles.push(probe.profile)
        video.set(probe.codec, entry)
    }

    const audio: { codec: string, maxChannels: number }[] = []
    for (const probe of audioProbes) {
        const type = `audio/mp4; codecs="${probe.mime}"`
        if (!inMatroska(probe.mime === "mp4a.6B" ? "mp3" : probe.mime, "audio")) continue
        let maxChannels = 0
        for (const channels of [6, 2]) {
            // canPlayType doesn't know the channel count: trusted for stereo only.
            if (await decodes(env, {
                type: "media-source",
                audio: { contentType: type, channels: String(channels), bitrate: channels > 2 ? 640_000 : 192_000, samplerate: 48_000 },
            }, type, channels === 2)) {
                maxChannels = channels
                break
            }
        }
        if (maxChannels > 0) audio.push({ codec: probe.codec, maxChannels })
    }

    const profile: DebridClient_ClientProfileBody = {
        preset: "browser",
        containers,
        video: Array.from(video.values()).map(v => ({
            codec: v.codec,
            maxBitDepth: v.maxBitDepth,
            // AV1's entries differ only by bit depth: any AV1 profile within it.
            ...(v.codec === "av1" ? {} : { profiles: v.profiles }),
        })),
        audio,
        // The player draws every kind itself: ASS with JASSUB, image subtitles on a canvas, text
        // with media-captions.
        subtitles: { text: true, ass: true, image: true },
        hls: env.mseHls ? "mse" : nativeHls ? "native" : undefined,
        selectsAudioTrack: env.canSwitchAudioTracks,
    }
    if (env.bandwidthKbps > 0) profile.bandwidthKbps = Math.round(env.bandwidthKbps)
    return profile
}

//
// Kept for a day per browser
//

export const CLIENT_PROFILE_STORAGE_KEY = "garceslab-client-profile"
export const BANDWIDTH_STORAGE_KEY = "garceslab-bandwidth-kbps"
export const CLIENT_PROFILE_MAX_AGE_MS = 24 * 60 * 60 * 1000
// Bumped when the probes change, so an older stored profile isn't used.
const CLIENT_PROFILE_VERSION = 1

export type KeyValueStorage = Pick<Storage, "getItem" | "setItem">

type StoredProfile = { version: number, savedAt: number, profile: DebridClient_ClientProfileBody }

/** The stored profile, when it is from this version and younger than a day. */
export function loadStoredProfile(storage: KeyValueStorage | null, now: number): DebridClient_ClientProfileBody | null {
    try {
        const raw = storage?.getItem(CLIENT_PROFILE_STORAGE_KEY)
        if (!raw) return null
        const stored = JSON.parse(raw) as StoredProfile
        if (stored?.version !== CLIENT_PROFILE_VERSION || typeof stored.savedAt !== "number") return null
        if (now - stored.savedAt < 0 || now - stored.savedAt >= CLIENT_PROFILE_MAX_AGE_MS) return null
        if (stored.profile?.preset !== "browser") return null
        return stored.profile
    }
    catch {
        return null
    }
}

export function saveStoredProfile(storage: KeyValueStorage | null, profile: DebridClient_ClientProfileBody, now: number) {
    try {
        // The bandwidth is read fresh for every start, not kept with the profile.
        const { bandwidthKbps: _bandwidth, ...rest } = profile
        storage?.setItem(CLIENT_PROFILE_STORAGE_KEY, JSON.stringify({ version: CLIENT_PROFILE_VERSION, savedAt: now, profile: rest }))
    }
    catch {
        // private window or full storage: built again next time
    }
}

/** hls.js's last estimate of the speed to this server (kbit/s, 0: none). */
export function loadBandwidthKbps(storage: KeyValueStorage | null): number {
    try {
        const v = Number(storage?.getItem(BANDWIDTH_STORAGE_KEY))
        return Number.isFinite(v) && v > 0 ? v : 0
    }
    catch {
        return 0
    }
}

export function saveBandwidthKbps(storage: KeyValueStorage | null, kbps: number) {
    if (!Number.isFinite(kbps) || kbps <= 0) return
    try {
        storage?.setItem(BANDWIDTH_STORAGE_KEY, String(Math.round(kbps)))
    }
    catch {
        // ignored
    }
}

/**
 * The bandwidth hint after Auto's original stalled (#100): under the original's bitrate (it didn't
 * fit), so the next episode on this connection starts converted instead of stalling again; the
 * hint hls.js measures next replaces it. 0 when the bitrate is unknown (nothing to save).
 */
export function bandwidthAfterStall(currentKbps: number, sourceKbps: number | null | undefined): number {
    if (!sourceKbps || sourceKbps <= 0) return 0
    const below = Math.floor(sourceKbps * 0.9)
    return currentKbps > 0 ? Math.min(currentKbps, below) : below
}

/** The profile to send: the stored one (with the latest bandwidth), else a new one, stored. */
export async function clientProfileFor(env: ProfileMediaEnv, storage: KeyValueStorage | null, now: number): Promise<DebridClient_ClientProfileBody> {
    const stored = loadStoredProfile(storage, now)
    const profile = stored ?? await buildClientProfile(env)
    if (!stored) saveStoredProfile(storage, profile, now)
    const bandwidth = env.bandwidthKbps > 0 ? Math.round(env.bandwidthKbps) : 0
    const { bandwidthKbps: _old, ...rest } = profile
    return bandwidth > 0 ? { ...rest, bandwidthKbps: bandwidth } : rest
}

//
// A codec the browser said it plays but failed on (#100, plan §8.5)
//

/** A codec as the profile names it: "h264" with its profile and bit depth, or an audio codec. */
export type ProfileCodec =
    | { kind: "video", codec: string, profile: string, bitDepth: number }
    | { kind: "audio", codec: string }

type TrackLike = { codecID?: string | null, codecPrivate?: string | null }

const avcProfiles: Record<number, string> = { 66: "baseline", 77: "main", 88: "extended", 100: "high", 110: "high10", 122: "high422", 244: "high444" }

// Code units of the codec data as the server's JSON sends it (bytes above 0x7F arrive as U+FFFD).
function privateByte(track: TrackLike, index: number): number | null {
    const p = track.codecPrivate
    if (!p || p.length <= index) return null
    const c = p.charCodeAt(index)
    return c < 0x80 ? c : null
}

/** The profile's name for a video track of the release's Matroska header (null: a codec it never lists). */
export function profileCodecOfVideoTrack(track: TrackLike): ProfileCodec | null {
    switch (track.codecID) {
        case "V_MPEG4/ISO/AVC": {
            const idc = privateByte(track, 1)
            const profile = idc !== null && privateByte(track, 0) === 1 ? (avcProfiles[idc] ?? "") : ""
            return { kind: "video", codec: "h264", profile, bitDepth: profile === "high10" ? 10 : 8 }
        }
        case "V_MPEGH/ISO/HEVC": {
            const b1 = privateByte(track, 1)
            const idc = b1 === null ? 0 : b1 & 0x1f
            const profile = idc === 1 ? "main" : idc === 2 ? "main10" : ""
            return { kind: "video", codec: "hevc", profile, bitDepth: idc === 2 ? 10 : 8 }
        }
        case "V_AV1":
            return { kind: "video", codec: "av1", profile: "", bitDepth: 8 }
    }
    return null
}

/** The profile's name for an audio track (null: a codec it never lists). */
export function profileCodecOfAudioTrack(track: TrackLike): ProfileCodec | null {
    const id = track.codecID ?? ""
    const codec = id.startsWith("A_AAC") ? "aac" : id === "A_AC3" ? "ac3" : id === "A_EAC3" ? "eac3" : id === "A_OPUS" ? "opus"
        : id === "A_FLAC" ? "flac" : id === "A_MPEG/L3" ? "mp3" : ""
    return codec ? { kind: "audio", codec } : null
}

/**
 * Which codec failed when the browser couldn't play a release it said it plays (MediaError 3 or
 * 4): the video's when no picture was decoded, else the audio track it was playing.
 */
export function failingCodec(
    header: { videoTracks?: TrackLike[] | null, audioTracks?: (TrackLike & { number?: number })[] | null } | null | undefined,
    pictureDecoded: boolean,
    playingAudioTrack: number | null | undefined,
): ProfileCodec | null {
    const video = header?.videoTracks?.[0]
    if (!pictureDecoded && video) {
        const c = profileCodecOfVideoTrack(video)
        if (c) return c
    }
    const audioTracks = header?.audioTracks ?? []
    const audio = audioTracks.find(t => t.number === playingAudioTrack) ?? audioTracks[0]
    if (audio) {
        const c = profileCodecOfAudioTrack(audio)
        if (c) return c
    }
    return video ? profileCodecOfVideoTrack(video) : null
}

/**
 * The profile without the codec that failed: a video profile is taken out of its codec's list (the
 * whole codec when its profile is unknown or it was the last one), an audio codec is taken out.
 */
export function withoutCodec(profile: DebridClient_ClientProfileBody, failed: ProfileCodec): DebridClient_ClientProfileBody {
    if (failed.kind === "audio") {
        return { ...profile, audio: (profile.audio ?? []).filter(a => a.codec !== failed.codec) }
    }
    const video = (profile.video ?? []).flatMap(v => {
        if (v.codec !== failed.codec) return [v]
        if (!failed.profile || !v.profiles?.length) {
            // No profile list (AV1) or an unknown profile: the bit depth is what can be lowered.
            if (failed.bitDepth > 8 && v.maxBitDepth > 8) return [{ ...v, maxBitDepth: 8 }]
            return []
        }
        const profiles = v.profiles.filter(p => p !== failed.profile)
        if (profiles.length === 0) return []
        const maxBitDepth = profiles.some(p => p.endsWith("10")) ? v.maxBitDepth : 8
        return [{ ...v, profiles, maxBitDepth }]
    })
    return { ...profile, video }
}

/** Marks the codec unsupported in this browser's stored profile (kept for the rest of its day). */
export function markCodecUnsupported(storage: KeyValueStorage | null, failed: ProfileCodec, now: number): DebridClient_ClientProfileBody | null {
    try {
        const raw = storage?.getItem(CLIENT_PROFILE_STORAGE_KEY)
        if (!raw) return null
        const stored = JSON.parse(raw) as StoredProfile
        const current = loadStoredProfile(storage, now)
        if (!current) return null
        const updated = withoutCodec(current, failed)
        storage?.setItem(CLIENT_PROFILE_STORAGE_KEY, JSON.stringify({ ...stored, profile: updated }))
        return updated
    }
    catch {
        return null
    }
}

/**
 * Whether a media error is evidence that the browser can't decode the release (step 13 review):
 * only once its metadata loaded or frames were decoded. Before that, an error 4 is as likely an
 * HTTP error of the stream (a relay restart, a debrid hiccup, a 5xx), which says nothing about the
 * codecs: such an error starts again as it was, without touching the profile.
 */
export function decodeFailureEvidence(readyState: number | undefined, decodedFrames: number | undefined): boolean {
    return (readyState ?? 0) >= 1 || (decodedFrames ?? 0) > 0
}

/** A codec's key, to tell failures of the same codec apart from others. */
export function codecKey(c: ProfileCodec): string {
    return c.kind === "video" ? `video:${c.codec}:${c.profile}:${c.bitDepth}` : `audio:${c.codec}`
}

/**
 * The codecs the browser failed on during this page's life, by the episodes they failed on. A
 * failure only takes the codec out for the restart (in memory); it is stored in the profile (for
 * the rest of its day) when the same codec fails again on another episode.
 */
export class CodecFailures {
    private episodes = new Map<string, Set<string>>()

    /** Records a failure; true when the codec has now failed on two different episodes. */
    record(c: ProfileCodec, episode: string): boolean {
        const key = codecKey(c)
        const seen = this.episodes.get(key) ?? new Set<string>()
        seen.add(episode)
        this.episodes.set(key, seen)
        return seen.size >= 2
    }
}
