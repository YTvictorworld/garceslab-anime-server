// Garceslab Anime (#100, plan §5.4): the server's OCR tracks of image subtitles in the browser's
// player: a ready one is added as a text track ("English (OCR, automatic)"), once per playback.
// Pure (ocr-tracks.test.ts).

import type { Playback_OCRTrack, VideoCore_VideoSubtitleTrack } from "@/api/generated/types"

/** The OCR tracks to add now: ready, with text, not added yet for this playback. */
export function ocrTracksToAdd(tracks: Playback_OCRTrack[] | null | undefined, added: ReadonlySet<string>): VideoCore_VideoSubtitleTrack[] {
    return (tracks ?? [])
        .filter(t => t.state === "ready" && !!t.content && !added.has(t.id))
        .map(t => ({ index: 0, label: t.name, language: t.language, type: "srt", content: t.content }))
}

/** The ids of the tracks ocrTracksToAdd returned (to mark them added). */
export function readyOcrTrackIds(tracks: Playback_OCRTrack[] | null | undefined, added: ReadonlySet<string>): string[] {
    return (tracks ?? []).filter(t => t.state === "ready" && !!t.content && !added.has(t.id)).map(t => t.id)
}
