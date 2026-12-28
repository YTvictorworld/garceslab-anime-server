import type { SharedPlayerPrefs } from "@/api/generated/types"

/**
 * Garceslab Anime (#393): the player settings a profile shares between the TV and the web, and
 * where the web player keeps them. The subtitle and audio languages live in the video core
 * settings, "Skip filler and recaps" in the media core preferences and the time zone in its own
 * setting (profile-time-zone.ts). With profiles on, ProfilePlayerPrefsSync reads and writes them
 * in the profile's `shared` section; the web section keeps only the per-device rest, so these
 * fields are left out of what is saved there. Pure, unit-tested in profile-shared-prefs.test.ts.
 */

export type SharedPrefs = SharedPlayerPrefs

const SHARED_KEYS = ["preferredSubtitleLanguages", "preferredAudioLanguages", "skipFillerEpisodes", "timeZone"] as const

type VideoCoreLike = { preferredSubtitleLanguage?: string, preferredAudioLanguage?: string }
type MediaCoreLike = { skipFillerEpisodes?: boolean }

/** The shared settings as this browser has them (only the values of the right type). */
export function localSharedPrefs(videoCore: VideoCoreLike, mediaCore: MediaCoreLike, timeZone: string): SharedPrefs {
    const out: SharedPrefs = {}
    if (typeof videoCore.preferredSubtitleLanguage === "string") out.preferredSubtitleLanguages = videoCore.preferredSubtitleLanguage
    if (typeof videoCore.preferredAudioLanguage === "string") out.preferredAudioLanguages = videoCore.preferredAudioLanguage
    if (typeof mediaCore.skipFillerEpisodes === "boolean") out.skipFillerEpisodes = mediaCore.skipFillerEpisodes
    if (typeof timeZone === "string") out.timeZone = timeZone
    return out
}

/** The video core settings with the profile's shared languages on top. */
export function withSharedVideoCore<T extends VideoCoreLike>(videoCore: T, shared: SharedPrefs | null | undefined): T {
    const next = { ...videoCore }
    if (typeof shared?.preferredSubtitleLanguages === "string") next.preferredSubtitleLanguage = shared.preferredSubtitleLanguages
    if (typeof shared?.preferredAudioLanguages === "string") next.preferredAudioLanguage = shared.preferredAudioLanguages
    return next
}

/** The media core preferences with the profile's shared "Skip filler and recaps" on top. */
export function withSharedMediaCore<T extends MediaCoreLike>(mediaCore: T, shared: SharedPrefs | null | undefined): T {
    if (typeof shared?.skipFillerEpisodes !== "boolean") return mediaCore
    return { ...mediaCore, skipFillerEpisodes: shared.skipFillerEpisodes }
}

/** The video core settings as saved in the web section: without the shared languages. */
export function withoutSharedVideoCore<T extends object>(videoCore: T): Omit<T, "preferredSubtitleLanguage" | "preferredAudioLanguage"> {
    const { preferredSubtitleLanguage: _s, preferredAudioLanguage: _a, ...rest } = videoCore as T & VideoCoreLike
    return rest
}

/** The media core preferences as saved in the web section: without "Skip filler and recaps". */
export function withoutSharedMediaCore<T extends object>(mediaCore: T): Omit<T, "skipFillerEpisodes"> {
    const { skipFillerEpisodes: _f, ...rest } = mediaCore as T & MediaCoreLike
    return rest
}

/** The shared settings that differ between two snapshots (what to save), or null. */
export function changedSharedPrefs(prev: SharedPrefs, next: SharedPrefs): SharedPrefs | null {
    const out: Record<string, unknown> = {}
    let changed = false
    for (const key of SHARED_KEYS) {
        if (next[key] !== undefined && next[key] !== prev[key]) {
            out[key] = next[key]
            changed = true
        }
    }
    return changed ? out as SharedPrefs : null
}

type MigrateSubtitleDefault = <T extends { preferredSubtitleLanguage?: string, subtitleDefaultVersion?: number }>(settings: T) => T | null

/**
 * What entering a profile does to the web player's settings (ProfilePlayerPrefsSync), the time
 * zone apart: the profile's web section replaces this browser's settings (this browser's stay when
 * the profile has none, and become its first copy), the profile's shared values go on top, and
 * the one-time Spanish-first subtitle default runs. A shared value the profile doesn't have yet
 * shows the player's default, never this browser's stored one (it may be another profile's), and
 * isn't saved until the viewer changes it. `seedWeb` is what to save in the web section (without
 * the shared fields), `seedShared` the shared values to save (the migrated subtitle languages).
 */
export function planProfilePrefsLoad<V extends VideoCoreLike & { subtitleDefaultVersion?: number }, M extends MediaCoreLike & { version: number }>(args: {
    web: { videoCore?: unknown, mediaCore?: unknown } | null | undefined
    shared: SharedPrefs | null | undefined
    localVideoCore: V
    localMediaCore: M
    /** The video core defaults (the shared languages the profile doesn't have yet). */
    videoCoreDefaults: VideoCoreLike
    mediaCoreDefaults: M
    migrateSubtitleDefault: MigrateSubtitleDefault
}): { videoCore: V, mediaCore: M, seedWeb: { videoCore?: object, mediaCore?: object }, seedShared: SharedPrefs } {
    const { web } = args
    const shared: SharedPrefs = {
        preferredSubtitleLanguages: args.shared?.preferredSubtitleLanguages ?? args.videoCoreDefaults.preferredSubtitleLanguage,
        preferredAudioLanguages: args.shared?.preferredAudioLanguages ?? args.videoCoreDefaults.preferredAudioLanguage,
        skipFillerEpisodes: args.shared?.skipFillerEpisodes ?? args.mediaCoreDefaults.skipFillerEpisodes,
    }
    const seedWeb: { videoCore?: object, mediaCore?: object } = {}
    const seedShared: SharedPrefs = {}

    const savedVideoCore = web?.videoCore && typeof web.videoCore === "object" ? web.videoCore as V : undefined
    const baseVideoCore = withSharedVideoCore(savedVideoCore ?? args.localVideoCore, shared)
    const migrated = args.migrateSubtitleDefault(baseVideoCore)
    const videoCore = migrated ?? baseVideoCore
    if (!savedVideoCore || migrated) seedWeb.videoCore = withoutSharedVideoCore(videoCore)
    if (migrated && migrated.preferredSubtitleLanguage !== baseVideoCore.preferredSubtitleLanguage
        && typeof migrated.preferredSubtitleLanguage === "string") {
        seedShared.preferredSubtitleLanguages = migrated.preferredSubtitleLanguage
    }

    let mediaCore = args.localMediaCore
    if (web?.mediaCore && typeof web.mediaCore === "object") {
        mediaCore = { ...args.mediaCoreDefaults, ...(web.mediaCore as Partial<M>), version: 2 }
    } else {
        seedWeb.mediaCore = withoutSharedMediaCore(mediaCore)
    }
    mediaCore = withSharedMediaCore(mediaCore, shared)
    return { videoCore, mediaCore, seedWeb, seedShared }
}

/** The last values known to be on the server (ProfilePlayerPrefsSync): the web section's objects
 * as JSON (without the shared fields) and the shared settings. */
export type SyncedSnapshot = { videoCore: string, mediaCore: string, shared: SharedPrefs }

/**
 * The snapshot after this tab took a value another tab on the profile saved (lib/storage/
 * other-tabs.ts): the profile has it already, so it counts as saved and this tab doesn't save it
 * again (which could undo a change made on the TV in between). `part` is which object it is.
 */
export function snapshotWithReceived(synced: SyncedSnapshot, part: "videoCore" | "mediaCore", value: object, videoCoreDefaults: VideoCoreLike): SyncedSnapshot {
    if (part === "videoCore") {
        const local = localSharedPrefs({ ...videoCoreDefaults, ...(value as VideoCoreLike) }, {}, "")
        return {
            ...synced,
            videoCore: JSON.stringify(withoutSharedVideoCore(value)),
            shared: { ...synced.shared, preferredSubtitleLanguages: local.preferredSubtitleLanguages, preferredAudioLanguages: local.preferredAudioLanguages },
        }
    }
    const skip = (value as MediaCoreLike).skipFillerEpisodes
    return {
        ...synced,
        mediaCore: JSON.stringify(withoutSharedMediaCore(value)),
        shared: { ...synced.shared, skipFillerEpisodes: typeof skip === "boolean" ? skip : synced.shared.skipFillerEpisodes },
    }
}
