// Garceslab Anime: which subtitle track the player starts on, and the fields of an ASS event
// from the server's extraData. Pure (video-core-subtitle-pick.test.ts); video-core-subtitles.ts
// uses them (it needs the browser to import).

import { isTrackLanguageMatch } from "../../../../lib/helpers/language"

export const NO_SUBTITLE_TRACK = -1

export type PickableTrack = { label?: string, language?: string, number: number, forced?: boolean, default?: boolean }

/** The track to start on; NO_SUBTITLE_TRACK for none. */
export function pickDefaultSubtitleTrack(
    preferredSubtitleLanguage: string,
    preferredSubtitleBlacklist: string | undefined,
    _tracks: PickableTrack[] | null,
): number {
    const preferredLanguages = preferredSubtitleLanguage
        .split(",")
        .map(lang => lang.trim())
        .filter(lang => lang.length > 0)

    const blacklistLabels = (preferredSubtitleBlacklist ?? "")
        .split(",")
        .map(label => label.trim().toLowerCase())
        .filter(label => label.length > 0)

    let tracks = _tracks ?? []
    // remove blacklisted tracks if there are more than one
    if (blacklistLabels.length && tracks.length > 1) {
        tracks = tracks.filter(t => !t.label || !blacklistLabels.some(bl => t.label?.toLowerCase().includes(bl)))
    }

    // Try each preferred language in order. Within it the full dialogue comes first: a default
    // track that isn't forced, then any that isn't forced; a forced track (signs and songs only)
    // only when it is the language's only one. Seanime took the forced one first, so a release
    // with "English" and "English (Signs)" started on the signs.
    for (const preferredLang of preferredLanguages) {
        if (preferredLang.toLowerCase() === "none") {
            return NO_SUBTITLE_TRACK
        }
        const found = tracks.filter(t => isTrackLanguageMatch(t, preferredLang))
        if (found.length) {
            const pick = found.find(t => t.default && !t.forced) ?? found.find(t => !t.forced) ?? found[0]
            return pick.number
        }
    }

    // No preferred language: the file's default track if it isn't forced; a forced track in a
    // language the person didn't ask for is never picked by itself, and neither is a random first
    // track.
    const dflt = tracks.find(t => t.default && !t.forced)
    return dflt ? dflt.number : NO_SUBTITLE_TRACK
}

/**
 * The ASS event fields from the server's extraData. The server sends the keys in lower case
 * ("marginl", "readorder"); Seanime read camelCase ("marginL", "readOrder"), so margins always fell
 * back to 0 and every event had ReadOrder 1. Both spellings are read (old servers).
 */
export function assEventFields(extraData: Record<string, string> | null | undefined): {
    marginL: number, marginR: number, marginV: number, readOrder: number, layer: number, name: string, effect: string
} {
    const get = (...keys: string[]) => {
        for (const k of keys) {
            const v = extraData?.[k]
            if (v !== undefined && v !== "") return v
        }
        return undefined
    }
    const num = (v: string | undefined, dflt: number) => {
        const n = v === undefined ? NaN : Number(v)
        return Number.isFinite(n) ? n : dflt
    }
    return {
        marginL: num(get("marginl", "marginL"), 0),
        marginR: num(get("marginr", "marginR"), 0),
        marginV: num(get("marginv", "marginV"), 0),
        readOrder: num(get("readorder", "readOrder"), 1),
        layer: num(get("layer"), 0),
        name: get("name") ?? "",
        effect: get("effect") ?? "",
    }
}
