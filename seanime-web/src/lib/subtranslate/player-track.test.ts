import { describe, expect, it } from "vitest"
import {
    hasTranslatedLinesNear,
    isAnnouncementForEpisode,
    resolveAnnouncement,
    linesToSubtitleEvents,
    shouldShowTranslatedTrack,
    srtTextToASS,
    TRANSLATED_TRACK_NUMBER,
    translatedTrackInfo,
    translatedTrackIsPreferred,
    translatedTrackLabel,
} from "./player-track"

const title = "Español latino (traducción automática)"
const track = { number: 90001, title, lang: "es-419", codec: "S_TEXT/ASS", header: "[Script Info]\nTitle: x\n\n[V4+ Styles]\nStyle: Main,Arial,20\n" }
const status = (over: object = {}) => ({ state: "translating" as const, jobId: "j1", kind: "translate", progress: 42, etaSec: 0, seq: 3, autoTranslate: true, track, ...over })
const spanishFirst = "es-419,spa,es,spanish,eng,en,english"

describe("when the web player shows the translated track", () => {
    it("a job being made, finished or waiting for the model", () => {
        for (const state of ["queued", "extracting", "translating", "ready", "offline"]) {
            expect(shouldShowTranslatedTrack(status({ state }) as any)).toBe(true)
        }
    })
    it("no job: the file has Spanish, nothing to translate from, the service is off, or the job ended badly", () => {
        expect(shouldShowTranslatedTrack(null)).toBe(false)
        expect(shouldShowTranslatedTrack({ state: "has-spanish", progress: 0, etaSec: 0, seq: 0, autoTranslate: true })).toBe(false)
        expect(shouldShowTranslatedTrack({ state: "none", progress: 0, etaSec: 0, seq: 0, autoTranslate: false })).toBe(false)
        for (const state of ["failed", "cancelled", "disabled", "no-source", "unknown"]) {
            expect(shouldShowTranslatedTrack(status({ state }) as any)).toBe(false)
        }
        expect(shouldShowTranslatedTrack(status({ track: undefined }) as any)).toBe(false)
        // A timing correction of a Spanish track is another thing (not this track).
        expect(shouldShowTranslatedTrack(status({ kind: "sync" }) as any)).toBe(false)
    })
})

describe("the track's name in the subtitle list", () => {
    it("shows the percentage while it is being made, the title once done", () => {
        expect(translatedTrackLabel(title, "translating", 42)).toBe(`${title} · 42 %`)
        expect(translatedTrackLabel(title, "queued", 0)).toBe(`${title} · 0 %`)
        expect(translatedTrackLabel(title, "extracting", 99.6)).toBe(`${title} · 99 %`)
        expect(translatedTrackLabel(title, "ready", 100)).toBe(title)
        expect(translatedTrackLabel(title, "offline", 30)).toBe(title)
    })
})

describe("the server's state belongs to the episode being played", () => {
    const payload = { mediaId: 7, episodeNumber: 3, subtitleTranslation: status() as any }
    it("same anime and episode (number or progress number)", () => {
        expect(isAnnouncementForEpisode(payload, 7, { episodeNumber: 3, progressNumber: 3 })).toBe(true)
        expect(isAnnouncementForEpisode(payload, 7, { episodeNumber: 15, progressNumber: 3 })).toBe(true)
    })
    it("a late answer for another episode or anime is ignored", () => {
        expect(isAnnouncementForEpisode(payload, 7, { episodeNumber: 4, progressNumber: 4 })).toBe(false)
        expect(isAnnouncementForEpisode(payload, 8, { episodeNumber: 3, progressNumber: 3 })).toBe(false)
        expect(isAnnouncementForEpisode(null, 7, { episodeNumber: 3 })).toBe(false)
        expect(isAnnouncementForEpisode(payload, 7, null)).toBe(false)
    })
})

describe("the track and its lines for the subtitle manager", () => {
    it("an ASS track with the server's header, Spanish, never forced or default", () => {
        const info = translatedTrackInfo(track, title)
        expect(info.number).toBe(TRANSLATED_TRACK_NUMBER)
        expect(info.name).toBe(title)
        expect(info.language).toBe("spa")
        expect(info.languageIETF).toBe("es-419")
        expect(info.forced).toBe(false)
        expect(info.default).toBe(false)
        expect(info.codecID).toBe("S_TEXT/ASS")
        // The manager cuts the last character (Matroska's NUL): the header keeps its styles.
        expect(info.codecPrivate!.slice(0, -1)).toContain("Style: Main,Arial,20")
    })
    it("an SRT source uses the player's default header", () => {
        expect(translatedTrackInfo({ ...track, codec: "S_TEXT/UTF8", header: "" }, title).codecPrivate).toBeUndefined()
    })
    it("ASS lines keep their style and fields; times become milliseconds; the id is the line's read order", () => {
        const [ev] = linesToSubtitleEvents([{
            trackNumber: 90001, readOrder: 12, start: 61.5, end: 63.25, text: "{\\i1}Hola{\\i0}", style: "Main",
            ass: { layer: "1", name: "Ana", marginL: "10", marginR: "20", marginV: "30", effect: "" },
        }], "S_TEXT/ASS")
        expect(ev).toEqual({
            trackNumber: TRANSLATED_TRACK_NUMBER, text: "{\\i1}Hola{\\i0}", startTime: 61500, duration: 1750, codecID: "S_TEXT/ASS",
            extraData: { _id: "subtranslate:12", readorder: "12", layer: "1", style: "Main", name: "Ana", marginl: "10", marginr: "20", marginv: "30", effect: "" },
        })
    })
    it("SRT lines become ASS text (the original shown while waiting comes in italics)", () => {
        const [ev] = linesToSubtitleEvents([{ trackNumber: 90001, readOrder: 1, start: 1, end: 2, text: "<i>Hello\nthere</i>", pending: true }], "S_TEXT/UTF8")
        expect(ev.text).toBe("{\\i1}Hello\\Nthere{\\i0}")
        expect(ev.extraData!.style).toBe("Default")
        expect(srtTextToASS("<b>a</b><br/><font color=\"red\">b</font>")).toBe("{\\b1}a{\\b0}\\Nb")
    })
    it("the translation of a line replaces the original shown while waiting (same id)", () => {
        const [pending] = linesToSubtitleEvents([{ trackNumber: 90001, readOrder: 5, start: 1, end: 2, text: "x", pending: true }], "S_TEXT/ASS")
        const [done] = linesToSubtitleEvents([{ trackNumber: 90001, readOrder: 5, start: 1, end: 2, text: "y" }], "S_TEXT/ASS")
        expect(pending.extraData!._id).toBe(done.extraData!._id)
    })
})

describe("translated lines near the position", () => {
    const line = (start: number, end: number, pending = false) => ({ trackNumber: 90001, readOrder: start, start, end, text: "t", pending })
    it("a translated line from 2 s before to 40 s after the position", () => {
        expect(hasTranslatedLinesNear([line(100, 102)], 101)).toBe(true)
        expect(hasTranslatedLinesNear([line(130, 132)], 100)).toBe(true)
        expect(hasTranslatedLinesNear([line(96, 98.5)], 100)).toBe(true)
    })
    it("the original shown while waiting doesn't count, nor lines far away", () => {
        expect(hasTranslatedLinesNear([line(100, 102, true)], 101)).toBe(false)
        expect(hasTranslatedLinesNear([line(10, 12), line(300, 302)], 100)).toBe(false)
        expect(hasTranslatedLinesNear([], 0)).toBe(false)
    })
})

describe("whether the translated track is the profile's choice", () => {
    const english = { number: 3, language: "eng", label: "English" }
    it("Spanish-first profile without a real Spanish track: the translation", () => {
        expect(translatedTrackIsPreferred(spanishFirst, "", [english], title)).toBe(true)
        expect(translatedTrackIsPreferred(spanishFirst, "", [], title)).toBe(true)
    })
    it("a forced or signs Spanish track never wins over the translation", () => {
        expect(translatedTrackIsPreferred(spanishFirst, "", [english, { number: 4, language: "spa", label: "Signs", forced: true }], title)).toBe(true)
        expect(translatedTrackIsPreferred(spanishFirst, "", [english, { number: 4, language: "spa", label: "Español (Carteles)", default: true }], title)).toBe(true)
    })
    it("English-first profile, or subtitles off: never by itself", () => {
        expect(translatedTrackIsPreferred("en,eng,english", "", [english], title)).toBe(false)
        expect(translatedTrackIsPreferred("none", "", [english], title)).toBe(false)
        expect(translatedTrackIsPreferred("eng,spa", "", [english], title)).toBe(false)
    })
})

describe("which playback the server's state belongs to", () => {
    const ep = { episodeNumber: 3, progressNumber: 3 }
    const payload = (jobId: string) => ({ mediaId: 7, episodeNumber: 3, subtitleTranslation: status({ jobId }) as any })

    it("taken by the first playback of its episode, also when it came before the watch event", () => {
        const fresh = { payload: payload("x"), playbackId: null }
        // Before the playback (open-and-await, repeated while the stream loads): kept.
        expect(resolveAnnouncement(fresh, "", 7, null)).toEqual({ next: fresh, status: null })
        const r = resolveAnnouncement(fresh, "pb-x", 7, ep)
        expect(r.status?.jobId).toBe("x")
        expect(r.next).toEqual({ payload: fresh.payload, playbackId: "pb-x" })
        // The same playback keeps using it.
        expect(resolveAnnouncement(r.next, "pb-x", 7, ep).status?.jobId).toBe("x")
    })

    it("another release of the same episode never gets the previous release's job", () => {
        const bound = { payload: payload("x"), playbackId: "pb-x" }
        // Release Y loads: the player shows nothing in between, the state is kept until Y shows.
        expect(resolveAnnouncement(bound, "", 7, null).next).toBe(bound)
        // Y shows before its own state came: X's is dropped, no track.
        expect(resolveAnnouncement(bound, "pb-y", 7, ep)).toEqual({ next: null, status: null })
        // Y's own state then applies to Y.
        const y = resolveAnnouncement({ payload: payload("y"), playbackId: null }, "pb-y", 7, ep)
        expect(y.status?.jobId).toBe("y")
    })

    it("a state for another episode doesn't apply, and waits for its own playback", () => {
        const other = { payload: { ...payload("z"), episodeNumber: 4 }, playbackId: null }
        expect(resolveAnnouncement(other, "pb-3", 7, ep)).toEqual({ next: other, status: null })
        expect(resolveAnnouncement(null, "pb-3", 7, ep)).toEqual({ next: null, status: null })
    })
})
