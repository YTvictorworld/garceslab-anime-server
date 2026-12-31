import { Models_DebridSettings, Models_Settings, Models_TorrentstreamSettings } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { buildPreferencesPatch, checkPinChange, preferencesFromStatus, resolutionToForm, resolutionToServer } from "./profile-preferences"

const settings = {
    library: { autoUpdateProgress: true, autoPlayNextEpisode: false, enableWatchContinuity: true, disableAnimeCardTrailers: false, showTorrentAvailability: true },
    anilist: { hideAudienceScore: false, enableAdultContent: false, blurAdultContent: true },
} as unknown as Models_Settings
const debrid = { streamAutoSelect: true, streamPreferredResolution: "1080p", includeDebridStreamInLibrary: false } as Models_DebridSettings
const torrentstream = { autoSelect: false, preferredResolution: "", includeInLibrary: true } as Models_TorrentstreamSettings

describe("preferencesFromStatus", () => {
    it("reads the profile's effective values from /status", () => {
        const p = preferencesFromStatus(settings, debrid, torrentstream)
        expect(p.autoUpdateProgress).toBe(true)
        expect(p.blurAdultContent).toBe(true)
        expect(p.showTorrentAvailability).toBe(true)
        expect(p.debridAutoSelect).toBe(true)
        expect(p.debridResolution).toBe("1080")
        expect(p.torrentResolution).toBe("-")
        expect(p.torrentIncludeInLibrary).toBe(true)
    })

    it("has safe values without status", () => {
        const p = preferencesFromStatus(undefined, null, undefined)
        expect(p.debridResolution).toBe("-")
        expect(p.autoUpdateProgress).toBe(false)
    })
})

describe("resolutions", () => {
    it("maps the highest to an empty value and back", () => {
        expect(resolutionToServer("-")).toBe("")
        expect(resolutionToServer("720")).toBe("720")
        expect(resolutionToForm("")).toBe("-")
        expect(resolutionToForm("720p")).toBe("720")
        expect(resolutionToForm("weird")).toBe("-")
    })
})

describe("buildPreferencesPatch", () => {
    const prev = preferencesFromStatus(settings, debrid, torrentstream)

    it("sends only what changed, in its section", () => {
        const next = { ...prev, disableAnimeCardTrailers: true, debridResolution: "-", torrentIncludeInLibrary: false, hideAudienceScore: true }
        expect(buildPreferencesPatch(prev, next)).toEqual({
            library: { disableAnimeCardTrailers: true },
            anilist: { hideAudienceScore: true },
            torrentstream: { includeInLibrary: false },
            debrid: { streamPreferredResolution: "" },
        })
    })

    it("sends nothing when nothing changed", () => {
        expect(buildPreferencesPatch(prev, { ...prev })).toBeNull()
    })

    it("sends the streaming choices with the server's names", () => {
        const next = { ...prev, torrentAutoSelect: true, torrentResolution: "480", debridAutoSelect: false, debridIncludeInLibrary: true }
        expect(buildPreferencesPatch(prev, next)).toEqual({
            torrentstream: { autoSelect: true, preferredResolution: "480" },
            debrid: { streamAutoSelect: false, includeDebridStreamInLibrary: true },
        })
    })
})

describe("checkPinChange", () => {
    it("asks for the current PIN when the profile has one", () => {
        expect(checkPinChange({ hasPin: true, currentPin: "", pin: "1234", confirm: "1234" })).toEqual({ ok: false, error: "Enter your current PIN." })
        expect(checkPinChange({ hasPin: true, currentPin: "1111", pin: "1234", confirm: "1234" })).toEqual({ ok: true, body: { pin: "1234", currentPin: "1111" } })
    })

    it("sets a first PIN without a current one", () => {
        expect(checkPinChange({ hasPin: false, currentPin: "", pin: "123456", confirm: "123456" })).toEqual({ ok: true, body: { pin: "123456" } })
    })

    it("checks the new PIN", () => {
        expect(checkPinChange({ hasPin: false, currentPin: "", pin: "12", confirm: "12" })).toEqual({ ok: false, error: "The PIN must be 4 to 6 digits." })
        expect(checkPinChange({ hasPin: false, currentPin: "", pin: "1234", confirm: "4321" })).toEqual({ ok: false, error: "The PINs don't match." })
    })

    it("removes the PIN with the current one", () => {
        expect(checkPinChange({ hasPin: true, currentPin: "1111", pin: "", confirm: "", remove: true })).toEqual({ ok: true, body: { pin: null, currentPin: "1111" } })
        expect(checkPinChange({ hasPin: false, currentPin: "", pin: "", confirm: "", remove: true }).ok).toBe(false)
    })
})
