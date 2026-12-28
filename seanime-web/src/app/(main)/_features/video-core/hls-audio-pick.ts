import type { HlsAudioTrack } from "./video-core-hls"
import { isTrackLanguageMatch } from "../../../../lib/helpers/language"

/**
 * The HLS audio rendition the player starts on: the first preferred language, else the
 * playlist's default, else the first one.
 *
 * Garceslab Anime (#376 review): a playback session marks the track the viewer picked
 * AUTOSELECT=YES (and DEFAULT=YES), and no other. When a rendition is marked so, only those are
 * candidates: picking English must not be undone by a Japanese-first language preference. A
 * playlist without the mark (Seanime's own transcoding, a session without a pick) keeps the old
 * rule over every rendition.
 *
 * Pure (no DOM), so vitest can load it (hls-audio-pick.test.ts).
 */
export function pickHlsAudioTrack(tracks: HlsAudioTrack[], preferredAudioLanguage: string): HlsAudioTrack | null {
    if (tracks.length === 0) return null
    const marked = tracks.filter(t => t.autoselect)
    const candidates = marked.length > 0 ? marked : tracks
    const preferred = preferredAudioLanguage.split(",").map(l => l.trim()).filter(l => l.length > 0)
    for (const lang of preferred) {
        const found = candidates.find(t => isTrackLanguageMatch({ language: t.language, label: t.name }, lang))
        if (found) return found
    }
    return candidates.find(t => t.default) ?? candidates[0]
}
