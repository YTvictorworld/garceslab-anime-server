// Garceslab Anime (#100, PR 1): can this browser play a torrent or debrid release as it is?
//
// The server sends the release's Matroska header with the "watch" event (codecs, the video's codec
// data, audio channels). Before the player loads the stream, this asks the browser, with
// MediaCapabilities and canPlayType, whether it can decode the video and at least one audio track,
// and whether it can open the container. When it can't, the player shows a plain message instead
// of a black screen. Nothing is converted on the server here: that comes later (#100, PR 2).
//
// Pure functions with the browser's answers passed in, so they are tested without a browser
// (browser-playback.test.ts, against the headers of the generated test videos).

import type { MKVParser_TrackInfo, Nullish } from "@/api/generated/types"
// Relative, so the unit tests (no path aliases) load it.
import { plainServerErrorMessage } from "../../../../lib/server/server-error-messages"

export type CanPlayTypeAnswer = "" | "maybe" | "probably"

/** What the check needs from the browser. */
export type BrowserMediaEnv = {
    canPlayType: (type: string) => CanPlayTypeAnswer
    /** navigator.mediaCapabilities.decodingInfo, when the browser has it. */
    decodingInfo?: (config: MediaDecodingConfiguration) => Promise<{ supported: boolean }>
    /** Chromium browsers (Chrome, Edge) open Matroska files through their WebM reader. */
    isChromium: boolean
    /** HTMLMediaElement.audioTracks exists (Safari; Chrome and Edge only behind a flag). */
    canSwitchAudioTracks: boolean
}

/** The part of the "watch" event the check reads. */
export type ReleaseHeader = {
    mimeType?: Nullish<string>
    mkvMetadata?: Nullish<{
        videoTracks?: Nullish<MKVParser_TrackInfo[]>
        audioTracks?: Nullish<MKVParser_TrackInfo[]>
    }>
}

export type CodecDescription = {
    /** RFC 6381 codec string for canPlayType ("" when the browser has no name for it). */
    codec: string
    /** Plain name shown to the person ("H.264 High 10 (Hi10p)"). */
    label: string
    /** Whether the TV (LG webOS) plays it as it is: chooses the advice in the message. */
    tvPlays: boolean
}

export type BrowserPlaybackVerdict =
    | {
    playable: true
    /** Audio track numbers this browser can't decode (shown in the audio menu). */
    unplayableAudioTracks: number[]
    /** Without audioTracks the browser plays one audio track: the first it can decode. */
    mainAudioTrack: number | null
    canSwitchAudioTracks: boolean
    /**
     * Set when the browser can't play the release's first audio track and plays a later one
     * instead (Chrome and Firefox both skip to the first track they can decode): said to the
     * person, so the language change isn't a surprise.
     */
    audioNotice?: string
}
    | {
    playable: false
    reason: "container" | "video" | "audio"
    message: string
}

export const ADVICE_TV = "Pick another release or watch it on the TV."
export const ADVICE_EXTERNAL = "Pick another release or open it in an external player."

/** The message for a release this browser can't play. Never names the debrid service. */
export function cantPlayMessage(what: "video" | "audio" | "video/audio", label: string | null, tvPlays: boolean): string {
    const named = label ? ` (${label})` : ""
    return `This browser can't play this release's ${what}${named}. ${tvPlays ? ADVICE_TV : ADVICE_EXTERNAL}`
}

//
// Codecs
//

// Code units of the codec data as the server's JSON sends it: binary bytes above 0x7F arrive as
// U+FFFD, so only bytes below 0x80 are trusted.
function codecPrivateByte(codecPrivate: Nullish<string>, index: number): number | null {
    if (!codecPrivate || codecPrivate.length <= index) return null
    const c = codecPrivate.charCodeAt(index)
    return c < 0x80 ? c : null
}

function hex2(n: number): string {
    return n.toString(16).toUpperCase().padStart(2, "0")
}

const h264Profiles: Record<number, string> = {
    66: "Baseline",
    77: "Main",
    88: "Extended",
    100: "High",
    110: "High 10 (Hi10p)",
    122: "High 4:2:2",
    244: "High 4:4:4",
}

/** The video track's codec, with H.264 and HEVC profiles read from the codec data. */
export function describeVideoTrack(track: MKVParser_TrackInfo): CodecDescription {
    const id = track.codecID || ""
    switch (id) {
        case "V_MPEG4/ISO/AVC": {
            // avcC: version, profile_idc, constraint flags, level_idc.
            const profile = codecPrivateByte(track.codecPrivate, 1)
            const compat = codecPrivateByte(track.codecPrivate, 2)
            const level = codecPrivateByte(track.codecPrivate, 3)
            if (profile === null || compat === null || level === null || codecPrivateByte(track.codecPrivate, 0) !== 1) {
                // Unreadable: assume the common High 8-bit; the player's error still catches it.
                return { codec: "avc1.640028", label: "H.264", tvPlays: true }
            }
            const name = h264Profiles[profile] ?? `profile ${profile}`
            return {
                codec: `avc1.${hex2(profile)}${hex2(compat)}${hex2(level)}`,
                label: `H.264 ${name}`,
                tvPlays: profile === 66 || profile === 77 || profile === 100,
            }
        }
        case "V_MPEGH/ISO/HEVC": {
            // hvcC: version, then profile space (2 bits), tier (1), profile_idc (5); level at byte 12.
            const b1 = codecPrivateByte(track.codecPrivate, 1)
            const profile = b1 === null ? 1 : (b1 & 0x1f)
            const level = codecPrivateByte(track.codecPrivate, 12) ?? 120
            const tenBit = profile === 2
            return {
                codec: `hvc1.${profile}.${tenBit ? 4 : 6}.L${level}.90`,
                label: tenBit ? "HEVC 10-bit" : "HEVC",
                tvPlays: profile === 1 || profile === 2,
            }
        }
        case "V_AV1":
            return { codec: "av01.0.08M.08", label: "AV1", tvPlays: false }
        case "V_VP9":
            return { codec: "vp09.00.40.08", label: "VP9", tvPlays: false }
        case "V_VP8":
            return { codec: "vp8", label: "VP8", tvPlays: false }
        case "V_MPEG2":
            return { codec: "", label: "MPEG-2", tvPlays: false }
        default:
            return { codec: "", label: id.replace(/^V_/, "") || "unknown", tvPlays: false }
    }
}

/** An audio track's codec. */
export function describeAudioTrack(track: MKVParser_TrackInfo): CodecDescription {
    const id = track.codecID || ""
    const channels = Number(track.audio?.Channels ?? 0)
    const layout = channels > 2 ? ` ${channels === 6 ? "5.1" : channels === 8 ? "7.1" : `${channels}ch`}` : ""
    if (id.startsWith("A_AAC")) return { codec: "mp4a.40.2", label: `AAC${layout}`, tvPlays: true }
    if (id === "A_AC3") return { codec: "ac-3", label: `Dolby Digital (AC-3)${layout}`, tvPlays: true }
    if (id === "A_EAC3") return { codec: "ec-3", label: `Dolby Digital Plus (E-AC-3)${layout}`, tvPlays: true }
    if (id === "A_OPUS") return { codec: "opus", label: `Opus${layout}`, tvPlays: true }
    if (id === "A_VORBIS") return { codec: "vorbis", label: `Vorbis${layout}`, tvPlays: false }
    if (id === "A_FLAC") return { codec: "flac", label: `FLAC${layout}`, tvPlays: channels <= 2 }
    if (id === "A_MPEG/L3") return { codec: "mp3", label: `MP3${layout}`, tvPlays: true }
    if (id.startsWith("A_DTS")) return { codec: "dtsc", label: `DTS${layout}`, tvPlays: false }
    if (id === "A_TRUEHD") return { codec: "mlpa", label: `Dolby TrueHD${layout}`, tvPlays: false }
    if (id.startsWith("A_PCM")) return { codec: "", label: `PCM${layout}`, tvPlays: false }
    return { codec: "", label: id.replace(/^A_/, "") || "unknown", tvPlays: false }
}

//
// Asking the browser
//

const webmVideoCodecs = new Set(["vp8", "vp09.00.40.08", "av01.0.08M.08"])
const webmAudioCodecs = new Set(["opus", "vorbis"])

function videoTypes(codec: string): string[] {
    const types = [`video/mp4; codecs="${codec}"`]
    if (webmVideoCodecs.has(codec)) types.push(`video/webm; codecs="${codec}"`)
    return types
}

function audioTypes(codec: string): string[] {
    if (codec === "mp3") return ["audio/mpeg", `audio/mp4; codecs="mp4a.6B"`]
    const types = [`audio/mp4; codecs="${codec}"`]
    if (webmAudioCodecs.has(codec)) types.push(`audio/webm; codecs="${codec}"`)
    if (codec === "flac") types.push("audio/flac")
    return types
}

async function capabilitiesSay(env: BrowserMediaEnv, config: MediaDecodingConfiguration): Promise<boolean> {
    if (!env.decodingInfo) return false
    try {
        const info = await env.decodingInfo(config)
        return !!info?.supported
    }
    catch {
        return false
    }
}

// A browser that opens Matroska itself (Chrome and Firefox since 2025) answers for each codec
// inside Matroska, which is what counts: Firefox decodes FLAC in MP4 but not in Matroska, and
// MediaCapabilities, asked about MP4, would say yes. Only "probably" counts.
function matroskaSays(env: BrowserMediaEnv, codec: string, kind: "video" | "audio"): boolean {
    const types = kind === "video"
        ? [`video/x-matroska; codecs="${codec}"`, `video/matroska; codecs="${codec}"`]
        : [`audio/x-matroska; codecs="${codec}"`, `video/x-matroska; codecs="${codec}"`, `audio/matroska; codecs="${codec}"`]
    return types.some(t => env.canPlayType(t) === "probably")
}

async function canDecodeVideo(env: BrowserMediaEnv, desc: CodecDescription, track: MKVParser_TrackInfo, nativeMatroska: boolean): Promise<boolean> {
    if (!desc.codec) return false
    if (nativeMatroska) return matroskaSays(env, desc.codec, "video")
    const types = videoTypes(desc.codec)
    if (types.some(t => env.canPlayType(t) === "probably")) return true
    const width = Number(track.video?.PixelWidth) || 1920
    const height = Number(track.video?.PixelHeight) || 1080
    for (const contentType of types) {
        if (await capabilitiesSay(env, {
            type: "file",
            video: { contentType, width, height, bitrate: 8_000_000, framerate: 24 },
        })) return true
    }
    return false
}

async function canDecodeAudio(env: BrowserMediaEnv, desc: CodecDescription, track: MKVParser_TrackInfo, nativeMatroska: boolean): Promise<boolean> {
    if (!desc.codec) return false
    // The browser downmixes more channels than the speakers have.
    if (nativeMatroska) return matroskaSays(env, desc.codec, "audio")
    const types = audioTypes(desc.codec)
    const channels = Number(track.audio?.Channels ?? 2) || 2
    // canPlayType doesn't know the channel count: trust it for stereo only.
    if (channels <= 2 && types.some(t => env.canPlayType(t) === "probably")) return true
    for (const contentType of types) {
        if (await capabilitiesSay(env, {
            type: "file",
            audio: { contentType, channels: String(channels), bitrate: 640_000, samplerate: 48_000 },
        })) return true
    }
    // Without MediaCapabilities, a decodable codec is downmixed by the browser.
    return !env.decodingInfo && types.some(t => env.canPlayType(t) === "probably")
}

function opensMatroskaItself(env: BrowserMediaEnv): boolean {
    return env.canPlayType("video/x-matroska") !== "" || env.canPlayType("video/matroska") !== ""
}

/**
 * Whether this browser can play the release as it is, and why not when it can't.
 * MP4 and other files without a Matroska header are only checked by container: the player's own
 * error (playbackErrorMessage) covers the rest.
 */
export async function checkBrowserPlayback(header: ReleaseHeader, env: BrowserMediaEnv): Promise<BrowserPlaybackVerdict> {
    const mkv = header.mkvMetadata
    const mimeType = (header.mimeType || "").toLowerCase()

    if (!mkv) {
        if (mimeType && env.canPlayType(mimeType) === "") {
            return {
                playable: false,
                reason: "container",
                message: `This browser can't open this release's file type. ${ADVICE_EXTERNAL}`,
            }
        }
        return { playable: true, unplayableAudioTracks: [], mainAudioTrack: null, canSwitchAudioTracks: env.canSwitchAudioTracks }
    }

    // Older Chromium browsers don't say they open Matroska, but do, through their WebM reader:
    // their codecs are asked about in MP4 and WebM.
    const nativeMatroska = opensMatroskaItself(env)
    if (!nativeMatroska && !env.isChromium) {
        return {
            playable: false,
            reason: "container",
            message: `This browser can't open this release's file type (MKV). Try Chrome or Edge. ${ADVICE_TV}`,
        }
    }

    const video = mkv.videoTracks?.[0]
    if (video) {
        const desc = describeVideoTrack(video)
        if (!(await canDecodeVideo(env, desc, video, nativeMatroska))) {
            return { playable: false, reason: "video", message: cantPlayMessage("video", desc.label, desc.tvPlays) }
        }
    }

    const audioTracks = mkv.audioTracks ?? []
    const unplayable: number[] = []
    let main: number | null = null
    for (const track of audioTracks) {
        if (await canDecodeAudio(env, describeAudioTrack(track), track, nativeMatroska)) {
            if (main === null) main = track.number
        } else {
            unplayable.push(track.number)
        }
    }
    if (audioTracks.length > 0 && main === null) {
        const first = audioTracks.find(t => t.default) ?? audioTracks[0]
        const desc = describeAudioTrack(first)
        const labels = Array.from(new Set(audioTracks.map(t => describeAudioTrack(t).label)))
        return {
            playable: false,
            reason: "audio",
            message: cantPlayMessage("audio", labels.length === 1 ? desc.label : labels.join(", "), audioTracks.every(t => describeAudioTrack(t).tvPlays)),
        }
    }

    const verdict: BrowserPlaybackVerdict = { playable: true, unplayableAudioTracks: unplayable, mainAudioTrack: main, canSwitchAudioTracks: env.canSwitchAudioTracks }
    const first = audioTracks[0]
    const played = audioTracks.find(t => t.number === main)
    if (first && played && played.number !== first.number) {
        verdict.audioNotice = `This browser can't play this release's first audio track, ${audioTrackLabel(first)}, so it plays the ${audioTrackLabel(played)} track instead.`
    }
    return verdict
}

// "English (DTS 5.1)": the track's name or language, and its codec.
function audioTrackLabel(track: MKVParser_TrackInfo): string {
    const lang = track.name || languageName(track.language || track.languageIETF || "")
    const codec = describeAudioTrack(track).label
    return lang ? `${lang} (${codec})` : codec
}

const languageNames: Record<string, string> = {
    eng: "English", en: "English", jpn: "Japanese", ja: "Japanese", spa: "Spanish", es: "Spanish",
    fre: "French", fra: "French", fr: "French", ger: "German", deu: "German", de: "German",
    ita: "Italian", it: "Italian", por: "Portuguese", pt: "Portuguese", chi: "Chinese", zho: "Chinese", zh: "Chinese",
    kor: "Korean", ko: "Korean", rus: "Russian", ru: "Russian",
}

function languageName(code: string): string {
    if (!code || code === "und") return ""
    return languageNames[code.toLowerCase()] ?? code.toUpperCase()
}

//
// Messages for errors after the check
//

/**
 * The player's message for a media element error, in plain words (the browser's own message is
 * technical and may quote the stream's address).
 */
export function playbackErrorMessage(code: number | null | undefined): string {
    switch (code) {
        case 1: // MEDIA_ERR_ABORTED
            return "Playback was stopped before the episode loaded. Try again."
        case 2: // MEDIA_ERR_NETWORK
            return "The connection to the server dropped. Check your connection and try again."
        case 3: // MEDIA_ERR_DECODE
        case 4: // MEDIA_ERR_SRC_NOT_SUPPORTED
            return cantPlayMessage("video/audio", null, true)
        default:
            return "Something went wrong while playing this episode. Try again or pick another release."
    }
}

// Names of the debrid services the server can use: never shown in a message.
const providerNames = /\b(torbox|real[\s-]?debrid|all[\s-]?debrid|premiumize|debrid[\s-]?link)\b/gi

/**
 * A server error made safe to show: no web addresses (a debrid download link carries the
 * account's token) and no debrid service names.
 */
export function sanitizeServerError(text: Nullish<string>): string {
    if (!text) return ""
    const plain = plainServerErrorMessage(text)
    if (plain) return plain
    return text
        .replace(/\b[a-z][a-z0-9+.-]*:\/\/\S+/gi, "[link]")
        .replace(/\{\{SERVER_URL\}\}\S*/g, "[link]")
        .replace(providerNames, "the streaming service")
        .trim()
}

/** The browser's media capabilities, read once per check. */
export function currentBrowserMediaEnv(isChromium: boolean): BrowserMediaEnv {
    const video = typeof document !== "undefined" ? document.createElement("video") : null
    const mc = typeof navigator !== "undefined" ? navigator.mediaCapabilities : undefined
    return {
        canPlayType: type => (video ? video.canPlayType(type) : "") as CanPlayTypeAnswer,
        decodingInfo: mc?.decodingInfo ? (config => mc.decodingInfo(config)) : undefined,
        isChromium,
        canSwitchAudioTracks: typeof HTMLMediaElement !== "undefined" && "audioTracks" in HTMLMediaElement.prototype,
    }
}
