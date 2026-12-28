import { describe, expect, it } from "vitest"
import { RenderedEvents, upsertAction } from "./video-core-rendered-events"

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
