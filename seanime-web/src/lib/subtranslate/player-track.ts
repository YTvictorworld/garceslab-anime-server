import type {
    MKVParser_SubtitleEvent,
    MKVParser_TrackInfo,
    SubTranslate_JobStatus,
    SubTranslate_Line,
    SubTranslate_State,
    SubTranslate_Track,
} from "@/api/generated/types"
// Relative, so the unit tests (no path aliases) load it.
import { pickDefaultSubtitleTrack, type PickableTrack } from "../../app/(main)/_features/video-core/video-core-subtitle-pick"
import { detectTrackLanguage } from "../helpers/language"

/**
 * Garceslab Anime: the server's automatic Spanish translation as a subtitle track of the web
 * player (docs/features/subtitle-translation.md, "What you notice"). Pure functions, tested in
 * player-track.test.ts; the session that feeds the player is native-player-translation.ts.
 */

/** The generated track's number (the server's domain.TrackNumber). */
export const TRANSLATED_TRACK_NUMBER = 90001

/** The native-player-subtitle-translation event (Go: debridstream.NativePlayerSubtitleTranslationPayload). */
export type NativePlayerSubtitleTranslationPayload = {
    mediaId: number
    episodeNumber: number
    subtitleTranslation?: SubTranslate_JobStatus | null
}

/** The subtitle-translation-chunk event (Go: subtranslate.Chunk). */
export type SubTranslateChunkEvent = {
    jobId: string
    seq: number
    lines?: SubTranslate_Line[]
    doneRanges?: number[][]
}

const RUNNING_STATES: SubTranslate_State[] = ["queued", "extracting", "translating"]
const TRACK_STATES: SubTranslate_State[] = [...RUNNING_STATES, "ready", "offline"]

/** Whether the job is still being made (its percentage shows). */
export function isTranslationRunning(state: SubTranslate_State | undefined): boolean {
    return !!state && RUNNING_STATES.includes(state)
}

/**
 * Whether the player shows the translated track for this state: a translation job of the file
 * (being made, finished, or waiting for the language model). A file with a complete Spanish
 * track, no text track to translate from, the service off, or a cancelled/failed job: no track.
 */
export function shouldShowTranslatedTrack(st: SubTranslate_JobStatus | null | undefined): st is SubTranslate_JobStatus & { jobId: string, track: SubTranslate_Track } {
    if (!st || !st.jobId || !st.track) return false
    if (st.kind && st.kind !== "translate") return false
    return TRACK_STATES.includes(st.state)
}

/** "Español latino (traducción automática) · 42 %" while it is being made, the title once done. */
export function translatedTrackLabel(title: string, state: SubTranslate_State | undefined, progress: number | undefined): string {
    if (!isTranslationRunning(state)) return title
    const pct = Math.max(0, Math.min(99, Math.round(progress ?? 0)))
    return `${title} · ${pct} %`
}

/** Whether a payload of the native player event belongs to the episode being played. */
export function isAnnouncementForEpisode(
    payload: NativePlayerSubtitleTranslationPayload | null | undefined,
    mediaId: number | null | undefined,
    episode: { episodeNumber?: number | null, progressNumber?: number | null } | null | undefined,
): boolean {
    if (!payload || !mediaId || payload.mediaId !== mediaId) return false
    if (!episode) return false
    return payload.episodeNumber === episode.episodeNumber || payload.episodeNumber === episode.progressNumber
}

/**
 * The track the subtitle manager adds: an ASS track whose header is the server's (the file's
 * styles, "(traducción automática)" in its title); an SRT source gets the player's default header.
 * The trailing character is cut by the manager (Matroska's CodecPrivate ends with a NUL).
 */
export function translatedTrackInfo(track: SubTranslate_Track, label: string): MKVParser_TrackInfo {
    const header = track.header?.trim() ? `${track.header.replace(/\s+$/, "")}\n\n` : ""
    return {
        number: TRANSLATED_TRACK_NUMBER,
        uid: TRANSLATED_TRACK_NUMBER,
        type: "subtitle" as MKVParser_TrackInfo["type"],
        codecID: "S_TEXT/ASS",
        name: label,
        language: "spa",
        languageIETF: track.lang || "es-419",
        default: false,
        forced: false,
        enabled: true,
        codecPrivate: header || undefined,
    }
}

const srtTags: [RegExp, string][] = [
    [/\r\n|\r|\n/g, "\\N"],
    [/<\s*br\s*\/?\s*>/gi, "\\N"],
    [/<\s*i\s*>/gi, "{\\i1}"], [/<\s*\/\s*i\s*>/gi, "{\\i0}"],
    [/<\s*b\s*>/gi, "{\\b1}"], [/<\s*\/\s*b\s*>/gi, "{\\b0}"],
    [/<\s*u\s*>/gi, "{\\u1}"], [/<\s*\/\s*u\s*>/gi, "{\\u0}"],
    [/<\s*s\s*>/gi, "{\\s1}"], [/<\s*\/\s*s\s*>/gi, "{\\s0}"],
    [/<[^>]*>/g, ""],
]

/** An SRT line's text as ASS text (what the server's Matroska reader does for SRT tracks). */
export function srtTextToASS(text: string): string {
    let out = text
    for (const [re, rep] of srtTags) out = out.replace(re, rep)
    return out
}

/** The id of a line in the subtitle manager: a later version of the same line replaces it. */
export function translatedLineId(readOrder: number): string {
    return `subtranslate:${readOrder}`
}

/** The server's lines (seconds) as the player's subtitle events (milliseconds) of the translated track. */
export function linesToSubtitleEvents(lines: SubTranslate_Line[], sourceCodec: string): MKVParser_SubtitleEvent[] {
    const ass = /ASS|SSA/i.test(sourceCodec || "")
    return lines.map(l => {
        const extraData: Record<string, string> = {
            _id: translatedLineId(l.readOrder),
            readorder: String(l.readOrder),
            layer: l.ass?.layer ?? "0",
            style: ass ? (l.style || "Default") : "Default",
            name: l.ass?.name ?? "",
            marginl: l.ass?.marginL ?? "0",
            marginr: l.ass?.marginR ?? "0",
            marginv: l.ass?.marginV ?? "0",
            effect: l.ass?.effect ?? "",
        }
        return {
            trackNumber: TRANSLATED_TRACK_NUMBER,
            text: ass ? l.text : srtTextToASS(l.text),
            startTime: Math.round(l.start * 1000),
            duration: Math.max(0, Math.round((l.end - l.start) * 1000)),
            codecID: "S_TEXT/ASS",
            extraData,
        }
    })
}

/** How far before and after the position a translated line counts as "near" (the server's urgent window). */
export const NEAR_BEFORE_SEC = 2
export const NEAR_AFTER_SEC = 40

/**
 * Whether the translated track has a real translation (not the original shown while waiting)
 * around the position: the moment the player may switch to it.
 */
export function hasTranslatedLinesNear(lines: Iterable<SubTranslate_Line>, positionSec: number): boolean {
    for (const l of lines) {
        if (l.pending) continue
        if (l.end >= positionSec - NEAR_BEFORE_SEC && l.start <= positionSec + NEAR_AFTER_SEC) return true
    }
    return false
}

function isSpanish(track: PickableTrack): boolean {
    return detectTrackLanguage({ language: track.language, label: track.label }) === "es"
}

/**
 * Whether the player would start on the translated track if it had been there from the start,
 * by the player's own rule (pickDefaultSubtitleTrack: the preferred languages in order, a forced
 * track never before the full dialogue). The file's own Spanish tracks are left out: the server
 * only translates a file without a complete Spanish track, so those are forced or signs tracks,
 * which never win over the translation.
 */
export function translatedTrackIsPreferred(
    preferredSubtitleLanguage: string,
    preferredSubtitleBlacklist: string | undefined,
    fileTracks: PickableTrack[],
    translatedLabel: string,
): boolean {
    const others = fileTracks.filter(t => t.number !== TRANSLATED_TRACK_NUMBER && !isSpanish(t))
    const translated: PickableTrack = { number: TRANSLATED_TRACK_NUMBER, language: "spa", label: translatedLabel, forced: false, default: false }
    return pickDefaultSubtitleTrack(preferredSubtitleLanguage, preferredSubtitleBlacklist, [...others, translated]) === TRANSLATED_TRACK_NUMBER
}

/** The server's latest state, and the playback that took it (null: none yet). */
export type BoundAnnouncement = {
    payload: NativePlayerSubtitleTranslationPayload
    playbackId: string | null
}

/**
 * Which translation state applies to the playback shown, and what to keep. A state is taken by
 * the first playback of its episode that shows up (it may come before that playback's "watch",
 * or while the server repeats "open-and-await"); once another playback is shown (another
 * release of the same episode, the same one started again), the old state is dropped, so its
 * job is never put on a file it doesn't belong to. The new playback's own state replaces it.
 */
export function resolveAnnouncement(
    current: BoundAnnouncement | null,
    playbackId: string,
    mediaId: number | null | undefined,
    episode: { episodeNumber?: number | null, progressNumber?: number | null } | null | undefined,
): { next: BoundAnnouncement | null, status: SubTranslate_JobStatus | null } {
    if (!current) return { next: null, status: null }
    if (!playbackId) return { next: current, status: null } // between playbacks: kept for the next one
    if (current.playbackId && current.playbackId !== playbackId) return { next: null, status: null }
    if (!isAnnouncementForEpisode(current.payload, mediaId, episode)) return { next: current, status: null }
    const next = current.playbackId === playbackId ? current : { ...current, playbackId }
    return { next, status: current.payload.subtitleTranslation ?? null }
}
