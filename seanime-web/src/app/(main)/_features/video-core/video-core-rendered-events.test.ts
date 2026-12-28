import { describe, expect, it } from "vitest"
import { eventsToPopulate, RenderedEvents, upsertAction } from "./video-core-rendered-events"

describe("updating the subtitle track on screen in place", () => {
    it("remembers where each appended event went", () => {
        const r = new RenderedEvents(90001)
        r.appended("a")
        r.appended(null) // an event that can't be replaced still takes a place
        r.appended("b")
        expect(r.indexOf("a")).toBe(0)
        expect(r.indexOf("b")).toBe(2)
        expect(r.indexOf("c")).toBeUndefined()
        expect(r.size).toBe(3)
    })

    it("a replaced line on screen is updated in place, not by redrawing the track (no flicker)", () => {
        const r = new RenderedEvents(90001)
        r.appended("subtranslate:5")
        expect(upsertAction({ onScreen: true, existed: true, rendered: r, track: 90001, key: "subtranslate:5" })).toBe("replace-in-place")
    })

    it("new lines are appended; a track not on screen only stores them", () => {
        const r = new RenderedEvents(90001)
        expect(upsertAction({ onScreen: true, existed: false, rendered: r, track: 90001, key: "x" })).toBe("append")
        expect(upsertAction({ onScreen: false, existed: true, rendered: r, track: 90001, key: "x" })).toBe("store")
    })

    it("redraws only when the place is unknown (another track's places, or none known)", () => {
        const other = new RenderedEvents(3)
        other.appended("x")
        expect(upsertAction({ onScreen: true, existed: true, rendered: other, track: 90001, key: "x" })).toBe("redraw")
        expect(upsertAction({ onScreen: true, existed: true, rendered: null, track: 90001, key: "x" })).toBe("redraw")
        const r = new RenderedEvents(90001)
        expect(upsertAction({ onScreen: true, existed: true, rendered: r, track: 90001, key: "x" })).toBe("redraw")
    })
})

// The manager's sequence (video-core-subtitles.ts): selectTrack/_reloadCurrentTrack set the track
// (new RenderedEvents), await the style customization, then populate every stored event except
// the ones drawn meanwhile. A fake renderer (an array) checks that a later in-place update hits
// the right line.
describe("a line that arrives while the track is being set up", () => {
    function setUp(stored: string[], arriving: string[]) {
        const renderer: string[] = []
        const map = new Map<string, string>(stored.map(k => [k, `orig ${k}`]))
        // 1. setTrack: places tracked from here.
        const r = new RenderedEvents(90001)
        // 2. During the awaited customization, new lines arrive (upsert: append and record).
        for (const k of arriving) {
            map.set(k, `orig ${k}`)
            expect(upsertAction({ onScreen: true, existed: false, rendered: r, track: 90001, key: k })).toBe("append")
            renderer.push(map.get(k)!)
            r.appended(k)
        }
        // 3. Populate: everything stored, except what was drawn meanwhile.
        for (const [k, text] of eventsToPopulate(r, map.entries())) {
            renderer.push(text)
            r.appended(k)
        }
        return { renderer, r }
    }

    it("is drawn once, and later in-place updates hit the right lines", () => {
        const { renderer, r } = setUp(["a", "b"], ["c"])
        expect(renderer).toHaveLength(3) // not 4: "c" isn't drawn twice
        expect(r.size).toBe(renderer.length)
        for (const k of ["a", "b", "c"]) {
            expect(upsertAction({ onScreen: true, existed: true, rendered: r, track: 90001, key: k })).toBe("replace-in-place")
            renderer[r.indexOf(k)!] = `es ${k}`
        }
        expect([...renderer].sort()).toEqual(["es a", "es b", "es c"])
    })

    it("without places (Seanime's translation on) everything is populated", () => {
        expect(eventsToPopulate(null, [["a", 1], ["b", 2]])).toEqual([["a", 1], ["b", 2]])
    })
})
