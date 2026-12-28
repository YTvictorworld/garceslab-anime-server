import { describe, expect, it } from "vitest"
import { migrateSubtitleDefault, VC_DEFAULT_SUBTITLE_LANGUAGES } from "../video-core/video-core-subtitle-default"
import {
    changedSharedPrefs,
    localSharedPrefs,
    planProfilePrefsLoad,
    snapshotWithReceived,
    withoutSharedMediaCore,
    withoutSharedVideoCore,
    withSharedMediaCore,
    withSharedVideoCore,
} from "./profile-shared-prefs"

const videoCoreDefaults = { preferredSubtitleLanguage: VC_DEFAULT_SUBTITLE_LANGUAGES, preferredAudioLanguage: "jpn,jp,jap,japanese" }
const mediaCoreDefaults = { version: 2, volume: 1, skipFillerEpisodes: false }

function plan(args: { web?: { videoCore?: unknown, mediaCore?: unknown } | null, shared?: Record<string, unknown> | null, localVideoCore?: Record<string, unknown>, localMediaCore?: Record<string, unknown> }) {
    return planProfilePrefsLoad({
        web: args.web,
        shared: args.shared as any,
        localVideoCore: (args.localVideoCore ?? { preferredSubtitleLanguage: "spa", preferredAudioLanguage: "jpn", subtitleDelay: 0, subtitleDefaultVersion: 2 }) as any,
        localMediaCore: (args.localMediaCore ?? { version: 2, volume: 0.5, skipFillerEpisodes: true }) as any,
        videoCoreDefaults,
        mediaCoreDefaults,
        migrateSubtitleDefault,
    })
}

describe("the shared settings' helpers (#393)", () => {
    it("reads the four shared settings from where the web player keeps them", () => {
        expect(localSharedPrefs({ preferredSubtitleLanguage: "spa", preferredAudioLanguage: "jpn" }, { skipFillerEpisodes: true }, "Europe/Madrid"))
            .toEqual({ preferredSubtitleLanguages: "spa", preferredAudioLanguages: "jpn", skipFillerEpisodes: true, timeZone: "Europe/Madrid" })
        expect(localSharedPrefs({}, {}, "")).toEqual({ timeZone: "" })
    })

    it("puts the profile's shared values on top, and leaves them out of the web section", () => {
        const vc = { preferredSubtitleLanguage: "eng", preferredAudioLanguage: "jpn", subtitleDelay: 1 }
        expect(withSharedVideoCore(vc, { preferredSubtitleLanguages: "es-419" })).toEqual({ ...vc, preferredSubtitleLanguage: "es-419" })
        expect(withSharedVideoCore(vc, null)).toEqual(vc)
        expect(withSharedMediaCore({ volume: 1, skipFillerEpisodes: false }, { skipFillerEpisodes: true })).toEqual({ volume: 1, skipFillerEpisodes: true })
        expect(withoutSharedVideoCore(vc)).toEqual({ subtitleDelay: 1 })
        expect(withoutSharedMediaCore({ volume: 1, skipFillerEpisodes: true })).toEqual({ volume: 1 })
        expect(vc.preferredSubtitleLanguage).toBe("eng")
    })

    it("saves only the shared values that changed", () => {
        expect(changedSharedPrefs({ timeZone: "", skipFillerEpisodes: false }, { timeZone: "", skipFillerEpisodes: true })).toEqual({ skipFillerEpisodes: true })
        expect(changedSharedPrefs({ timeZone: "UTC" }, { timeZone: "UTC" })).toBeNull()
        expect(changedSharedPrefs({ timeZone: "UTC" }, { timeZone: "" })).toEqual({ timeZone: "" })
    })
})

describe("entering a profile (#393)", () => {
    it("a profile with shared values: they apply over its web settings, nothing to save", () => {
        const got = plan({
            web: { videoCore: { preferredSubtitleLanguage: "old", subtitleDelay: 2, subtitleDefaultVersion: 2 }, mediaCore: { volume: 0.2 } },
            shared: { preferredSubtitleLanguages: "es-419,spa", preferredAudioLanguages: "jpn", skipFillerEpisodes: true, timeZone: "Europe/Madrid" },
        })
        expect(got.videoCore).toEqual({ preferredSubtitleLanguage: "es-419,spa", preferredAudioLanguage: "jpn", subtitleDelay: 2, subtitleDefaultVersion: 2 })
        expect(got.mediaCore).toEqual({ version: 2, volume: 0.2, skipFillerEpisodes: true })
        expect(got.seedWeb).toEqual({})
        expect(got.seedShared).toEqual({})
    })

    it("a value set on the TV shows on the web", () => {
        const got = plan({ web: { videoCore: { subtitleDelay: 0, subtitleDefaultVersion: 2 }, mediaCore: { volume: 1 } }, shared: { skipFillerEpisodes: true, preferredSubtitleLanguages: "eng" } })
        expect(got.videoCore.preferredSubtitleLanguage).toBe("eng")
        expect(got.mediaCore.skipFillerEpisodes).toBe(true)
        // The audio languages the profile doesn't have yet: the player's default, nothing saved.
        expect(got.videoCore.preferredAudioLanguage).toBe("jpn,jp,jap,japanese")
        expect(got.seedShared).toEqual({})
    })

    it("a new profile takes this browser's per-device settings as its first copy, without the shared fields", () => {
        const got = plan({ web: null, shared: null })
        expect(got.seedWeb).toEqual({ videoCore: { subtitleDelay: 0, subtitleDefaultVersion: 2 }, mediaCore: { version: 2, volume: 0.5 } })
    })

    it("never takes the shared settings from this browser's storage, which may be another profile's (review L3)", () => {
        // The browser's stored settings were written by another profile: French, skip filler on.
        const got = plan({
            web: null, shared: null,
            localVideoCore: { preferredSubtitleLanguage: "fra", preferredAudioLanguage: "fra", subtitleDefaultVersion: 2 },
            localMediaCore: { version: 2, volume: 1, skipFillerEpisodes: true },
        })
        expect(got.seedShared).toEqual({})
        expect(got.videoCore.preferredSubtitleLanguage).toBe(VC_DEFAULT_SUBTITLE_LANGUAGES)
        expect(got.videoCore.preferredAudioLanguage).toBe("jpn,jp,jap,japanese")
        expect(got.mediaCore.skipFillerEpisodes).toBe(false)
    })

    it("the old English-only default moves to Spanish once, in the shared languages", () => {
        const got = plan({ web: { videoCore: { subtitleDelay: 0 }, mediaCore: { volume: 1 } }, shared: { preferredSubtitleLanguages: "en,eng,english", preferredAudioLanguages: "jpn", skipFillerEpisodes: false } })
        expect(got.videoCore.preferredSubtitleLanguage).toBe(VC_DEFAULT_SUBTITLE_LANGUAGES)
        expect(got.seedShared).toEqual({ preferredSubtitleLanguages: VC_DEFAULT_SUBTITLE_LANGUAGES })
        expect(got.seedWeb).toEqual({ videoCore: { subtitleDelay: 0, subtitleDefaultVersion: 2 } })

        // Already moved on this profile's web settings: an English list stays.
        const again = plan({ web: { videoCore: { subtitleDefaultVersion: 2 }, mediaCore: { volume: 1 } }, shared: { preferredSubtitleLanguages: "en,eng,english", preferredAudioLanguages: "jpn", skipFillerEpisodes: false } })
        expect(again.videoCore.preferredSubtitleLanguage).toBe("en,eng,english")
        expect(again.seedShared).toEqual({})
        expect(again.seedWeb).toEqual({})
    })
})

describe("a value taken from another tab on the profile (second review, L-b)", () => {
    it("counts as saved: the tab has nothing to save afterwards", () => {
        const synced = {
            videoCore: JSON.stringify({ subtitleDelay: 0 }),
            mediaCore: JSON.stringify({ version: 2, volume: 1 }),
            shared: { preferredSubtitleLanguages: "spa", preferredAudioLanguages: "jpn", skipFillerEpisodes: false, timeZone: "" },
        }
        const videoCore = { preferredSubtitleLanguage: "fra", subtitleDelay: 2 }
        const mediaCore = { version: 2, volume: 0.4, skipFillerEpisodes: true }
        let next = snapshotWithReceived(synced, "videoCore", videoCore, videoCoreDefaults)
        next = snapshotWithReceived(next, "mediaCore", mediaCore, videoCoreDefaults)

        // What the save step compares (ProfilePlayerPrefsSync): nothing differs.
        expect(JSON.stringify(withoutSharedVideoCore(videoCore))).toBe(next.videoCore)
        expect(JSON.stringify(withoutSharedMediaCore(mediaCore))).toBe(next.mediaCore)
        const now = localSharedPrefs({ ...videoCoreDefaults, ...videoCore }, mediaCore, "")
        expect(changedSharedPrefs(next.shared, now)).toBeNull()
        // The audio languages the other tab didn't set read as the default, like the save step.
        expect(next.shared.preferredAudioLanguages).toBe(videoCoreDefaults.preferredAudioLanguage)
        expect(next.shared.timeZone).toBe("")
    })
})
