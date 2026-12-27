import { describe, expect, it } from "vitest"
import { assEventFields, NO_SUBTITLE_TRACK, pickDefaultSubtitleTrack } from "./video-core-subtitle-pick"

const pref = "es-419,spa,es,spanish,eng,en,english"

describe("the subtitle track the player starts on", () => {
    it("the full dialogue before the forced (signs) track of the same language (test-server run)", () => {
        const tracks = [
            { number: 3, language: "eng", label: "English", forced: true },
            { number: 4, language: "eng", label: "English Full" },
        ]
        expect(pickDefaultSubtitleTrack(pref, "", tracks)).toBe(4)
        // A default track that isn't forced wins within the language.
        expect(pickDefaultSubtitleTrack(pref, "", [
            { number: 3, language: "eng", label: "Signs", forced: true, default: true },
            { number: 4, language: "eng", label: "Dialogue" },
            { number: 5, language: "eng", label: "Dialogue (honorifics)", default: true },
        ])).toBe(5)
        // A forced track only when it is the language's only one.
        expect(pickDefaultSubtitleTrack(pref, "", [{ number: 3, language: "eng", forced: true }])).toBe(3)
    })

    it("preferred languages in order, as before", () => {
        expect(pickDefaultSubtitleTrack(pref, "", [
            { number: 1, language: "eng", default: true },
            { number: 2, language: "es-419" },
        ])).toBe(2)
        expect(pickDefaultSubtitleTrack("none", "", [{ number: 1, language: "eng", default: true }])).toBe(NO_SUBTITLE_TRACK)
    })

    it("no preferred language: the default track if it isn't forced, never a forced or a random one", () => {
        expect(pickDefaultSubtitleTrack("spa", "", [
            { number: 1, language: "fre", forced: true, default: true },
            { number: 2, language: "ger" },
        ])).toBe(NO_SUBTITLE_TRACK)
        expect(pickDefaultSubtitleTrack("spa", "", [
            { number: 1, language: "fre", forced: true },
            { number: 2, language: "ger", default: true },
        ])).toBe(2)
        expect(pickDefaultSubtitleTrack("spa", "", [{ number: 1, language: "fre" }])).toBe(NO_SUBTITLE_TRACK)
    })

    it("the blacklist still drops tracks by label", () => {
        expect(pickDefaultSubtitleTrack("eng", "signs", [
            { number: 1, language: "eng", label: "Signs & Songs" },
            { number: 2, language: "eng", label: "Full", forced: true },
        ])).toBe(2)
    })
})

describe("ASS event fields from the server", () => {
    it("reads the server's lower-case keys (and old camelCase ones)", () => {
        expect(assEventFields({ marginl: "10", marginr: "20", marginv: "30", readorder: "7", layer: "2", name: "Ana", effect: "fx" }))
            .toEqual({ marginL: 10, marginR: 20, marginV: 30, readOrder: 7, layer: 2, name: "Ana", effect: "fx" })
        expect(assEventFields({ marginL: "5", readOrder: "3" })).toMatchObject({ marginL: 5, readOrder: 3 })
        expect(assEventFields(undefined)).toEqual({ marginL: 0, marginR: 0, marginV: 0, readOrder: 1, layer: 0, name: "", effect: "" })
        expect(assEventFields({ marginl: "x" }).marginL).toBe(0)
    })
})
