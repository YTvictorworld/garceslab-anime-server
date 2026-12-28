// Garceslab Anime (#100, owner decisions 2026-12-27): the quality menu during direct play, and
// what a stalling direct play does. Pure (direct-quality.test.ts).
//
// Direct play has no playback session, so the menu is built here: Original (playing), Auto and the
// converted qualities the file allows. Picking one other than Original starts the episode again
// through the server at the same moment (the §9.3 restart, same release and file). When direct
// play stalls (the stall rule of original-stall.ts), the episode starts again on Auto, converted
// under the original's bitrate, unless the person picked Original on this network in this
// browser: then a one-time hint suggests Auto or a lower quality.

import type { MKVParser_Metadata } from "@/api/generated/types"
import type { PlaybackQuality, QualityMenuOption } from "./playback-quality"
import { aboutMbps } from "./playback-quality"

const TIERS: { quality: PlaybackQuality, width: number, height: number }[] = [
    { quality: "1080p", width: 1920, height: 1080 },
    { quality: "720p", width: 1280, height: 720 },
    { quality: "480p", width: 854, height: 480 },
]

/** The video's size from the file's header (0×0: unknown). */
export function videoSize(meta: Pick<MKVParser_Metadata, "videoTracks"> | null | undefined): { width: number, height: number } {
    const v = meta?.videoTracks?.[0]?.video
    return { width: v?.PixelWidth ?? 0, height: v?.PixelHeight ?? 0 }
}

/** The file's average bitrate (kbit/s) from its size and duration (0: unknown). */
export function sourceKbps(contentLength: number | null | undefined, durationSeconds: number | null | undefined): number {
    if (!contentLength || !durationSeconds || contentLength <= 0 || durationSeconds <= 0) return 0
    return Math.round(contentLength * 8 / durationSeconds / 1000)
}

/**
 * The menu during direct play, in the menu's order: Auto, Original (with the bitrate when known)
 * and the converted qualities no larger than the video (as the server offers them: either side
 * reaching the tier's). An unknown size offers every tier (the server maps a pick to what the file
 * allows).
 */
export function directQualityOptions(size: { width: number, height: number }, kbps: number): QualityMenuOption[] {
    const known = size.width > 0 && size.height > 0
    const tiers = TIERS.filter(t => !known || size.width >= t.width || size.height >= t.height)
    if (tiers.length === 0) return [{ value: "original", label: "Original" }]
    const original: QualityMenuOption = { value: "original", label: "Original" }
    const about = aboutMbps(kbps)
    if (about) original.moreInfo = about
    return [
        { value: "auto", label: "Auto" },
        original,
        ...tiers.map(t => ({ value: t.quality, label: t.quality })),
    ]
}

/** What picking a quality during direct play does: nothing for Original, else a restart with it. */
export function directQualityChange(quality: PlaybackQuality): { quality: PlaybackQuality } | null {
    return quality === "original" ? null : { quality }
}

export type DirectStallAction =
/** Start again on Auto (converted under the original's bitrate). */
    | { kind: "restart", changes: { quality: "auto", originalStalled: true } }
    /** The person picked Original here: say once that Auto or a lower quality would play. */
    | { kind: "hint" }

/** What a stalling direct play does, given the pick remembered for this network (null: none). */
export function directStallAction(pickedHere: PlaybackQuality | null): DirectStallAction {
    if (pickedHere === "original") return { kind: "hint" }
    return { kind: "restart", changes: { quality: "auto", originalStalled: true } }
}

export const DIRECT_STALL_NOTICE = "This connection can't carry the original quality; it continues on Auto."
export const DIRECT_STALL_HINT = "This is stalling: pick Auto or a lower quality in Settings → Quality."
