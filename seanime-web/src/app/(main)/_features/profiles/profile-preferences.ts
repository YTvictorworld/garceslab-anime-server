// Garceslab Anime (#101): a profile's own viewer preferences in the portal (Settings →
// Preferences). They were server settings; now each profile keeps its own, saved through
// PATCH /api/v1/profiles/me/settings. The values shown are the profile's effective ones, as
// /status gives them (the profile's value, else the server's).

import { Models_DebridSettings, Models_Settings, Models_TorrentstreamSettings } from "@/api/generated/types"

export type ViewerPreferences = {
    // Episodes
    autoUpdateProgress: boolean
    autoPlayNextEpisode: boolean
    enableWatchContinuity: boolean
    // Anime display
    disableAnimeCardTrailers: boolean
    hideAudienceScore: boolean
    enableAdultContent: boolean
    blurAdultContent: boolean
    // Streaming
    showTorrentAvailability: boolean
    torrentAutoSelect: boolean
    /** "-" = the highest */
    torrentResolution: string
    torrentIncludeInLibrary: boolean
    debridAutoSelect: boolean
    /** "-" = the highest */
    debridResolution: string
    debridIncludeInLibrary: boolean
}

/** The preferred resolutions a profile can choose ("-" is the highest, stored as ""). */
export const RESOLUTION_OPTIONS = [
    { label: "Highest", value: "-" },
    { label: "480p", value: "480" },
    { label: "720p", value: "720" },
    { label: "1080p", value: "1080" },
]

const KNOWN_RESOLUTIONS = new Set(["480", "720", "1080", "2160"])

/** A stored resolution as the form shows it ("1080p" from the TV is "1080"). */
export function resolutionToForm(v: string | undefined | null): string {
    const n = (v ?? "").trim().replace(/p$/i, "")
    return KNOWN_RESOLUTIONS.has(n) ? n : "-"
}

/** A form resolution as the server stores it. */
export function resolutionToServer(v: string): string {
    return v === "-" ? "" : v
}

/** The profile's effective preferences, from /status (its own values, else the server's). */
export function preferencesFromStatus(
    settings: Models_Settings | undefined | null,
    debrid: Models_DebridSettings | undefined | null,
    torrentstream: Models_TorrentstreamSettings | undefined | null,
): ViewerPreferences {
    const lib = settings?.library
    const al = settings?.anilist
    return {
        autoUpdateProgress: !!lib?.autoUpdateProgress,
        autoPlayNextEpisode: !!lib?.autoPlayNextEpisode,
        enableWatchContinuity: !!lib?.enableWatchContinuity,
        disableAnimeCardTrailers: !!lib?.disableAnimeCardTrailers,
        hideAudienceScore: !!al?.hideAudienceScore,
        enableAdultContent: !!al?.enableAdultContent,
        blurAdultContent: !!al?.blurAdultContent,
        showTorrentAvailability: !!lib?.showTorrentAvailability,
        torrentAutoSelect: !!torrentstream?.autoSelect,
        torrentResolution: resolutionToForm(torrentstream?.preferredResolution),
        torrentIncludeInLibrary: !!torrentstream?.includeInLibrary,
        debridAutoSelect: !!debrid?.streamAutoSelect,
        debridResolution: resolutionToForm(debrid?.streamPreferredResolution),
        debridIncludeInLibrary: !!debrid?.includeDebridStreamInLibrary,
    }
}

export type PreferencesPatch = {
    library?: Record<string, boolean>
    anilist?: Record<string, boolean>
    torrentstream?: Record<string, boolean | string>
    debrid?: Record<string, boolean | string>
}

/**
 * The PATCH body of what changed between prev and next (only the changed keys: the server
 * changes those and keeps the rest). null when nothing changed.
 */
export function buildPreferencesPatch(prev: ViewerPreferences, next: ViewerPreferences): PreferencesPatch | null {
    const patch: PreferencesPatch = {}
    const put = <S extends keyof PreferencesPatch>(section: S, key: string, value: boolean | string) => {
        const s = (patch[section] ?? {}) as Record<string, boolean | string>
        s[key] = value
        ;(patch as Record<string, unknown>)[section] = s
    }
    const libraryKeys = ["autoUpdateProgress", "autoPlayNextEpisode", "enableWatchContinuity", "disableAnimeCardTrailers", "showTorrentAvailability"] as const
    for (const k of libraryKeys) {
        if (prev[k] !== next[k]) put("library", k, next[k])
    }
    for (const k of ["hideAudienceScore", "enableAdultContent", "blurAdultContent"] as const) {
        if (prev[k] !== next[k]) put("anilist", k, next[k])
    }
    if (prev.torrentAutoSelect !== next.torrentAutoSelect) put("torrentstream", "autoSelect", next.torrentAutoSelect)
    if (prev.torrentResolution !== next.torrentResolution) put("torrentstream", "preferredResolution", resolutionToServer(next.torrentResolution))
    if (prev.torrentIncludeInLibrary !== next.torrentIncludeInLibrary) put("torrentstream", "includeInLibrary", next.torrentIncludeInLibrary)
    if (prev.debridAutoSelect !== next.debridAutoSelect) put("debrid", "streamAutoSelect", next.debridAutoSelect)
    if (prev.debridResolution !== next.debridResolution) put("debrid", "streamPreferredResolution", resolutionToServer(next.debridResolution))
    if (prev.debridIncludeInLibrary !== next.debridIncludeInLibrary) put("debrid", "includeDebridStreamInLibrary", next.debridIncludeInLibrary)
    return Object.keys(patch).length ? patch : null
}

export type PinChangeInput = {
    /** The profile has a PIN now (the old one must be typed). */
    hasPin: boolean
    currentPin: string
    /** The new PIN and its repetition; both empty with remove = true removes the PIN. */
    pin: string
    confirm: string
    remove?: boolean
}

export type PinChangeCheck =
    | { ok: true, body: { pin: string | null, currentPin?: string } }
    | { ok: false, error: string }

/**
 * Checks "My profile" → PIN before it is sent. The portal always asks for the current PIN of a
 * profile that has one (the server also accepts a recent PIN session, which is the TV's flow).
 */
export function checkPinChange(input: PinChangeInput): PinChangeCheck {
    const digits = /^\d{4,6}$/
    if (input.hasPin && !digits.test(input.currentPin)) {
        return { ok: false, error: "Enter your current PIN." }
    }
    const currentPin = input.hasPin ? input.currentPin : undefined
    if (input.remove) {
        if (!input.hasPin) return { ok: false, error: "This profile has no PIN." }
        return { ok: true, body: { pin: null, currentPin } }
    }
    if (!digits.test(input.pin)) return { ok: false, error: "The PIN must be 4 to 6 digits." }
    if (input.pin !== input.confirm) return { ok: false, error: "The PINs don't match." }
    return { ok: true, body: currentPin !== undefined ? { pin: input.pin, currentPin } : { pin: input.pin } }
}
