import { describe, expect, it } from "vitest"
import { LONG_STALL_MS, OriginalStallWatch, SEEK_GRACE_MS, STALL_WINDOW_MS } from "./original-stall"

describe("Auto's original steps down when it stalls", () => {
    it("two stalls within a minute", () => {
        const w = new OriginalStallWatch()
        w.playing(0)
        expect(w.waiting(10_000)).toBe(false)
        w.playing(11_000)
        expect(w.waiting(10_000 + STALL_WINDOW_MS - 1)).toBe(true)
    })

    it("not two stalls further apart than a minute", () => {
        const w = new OriginalStallWatch()
        w.playing(0)
        expect(w.waiting(10_000)).toBe(false)
        w.playing(11_000)
        expect(w.waiting(10_000 + STALL_WINDOW_MS)).toBe(false)
        w.playing(10_000 + STALL_WINDOW_MS + 500)
        expect(w.check(10_000 + STALL_WINDOW_MS + 500 + LONG_STALL_MS)).toBe(false)
    })

    it("one stall that lasts 6 s", () => {
        const w = new OriginalStallWatch()
        w.playing(0)
        expect(w.waiting(5_000)).toBe(false)
        expect(w.check(5_000 + LONG_STALL_MS - 1)).toBe(false)
        expect(w.check(5_000 + LONG_STALL_MS)).toBe(true)
    })

    it("a short stall that ended doesn't count as a long one", () => {
        const w = new OriginalStallWatch()
        w.playing(0)
        w.waiting(5_000)
        w.playing(6_000)
        expect(w.check(5_000 + LONG_STALL_MS * 2)).toBe(false)
    })

    it("waiting at the start (before the video first plays) isn't a stall", () => {
        const w = new OriginalStallWatch()
        expect(w.waiting(0)).toBe(false)
        expect(w.waiting(1_000)).toBe(false)
        expect(w.check(LONG_STALL_MS * 3)).toBe(false)
    })

    it("waiting right after a seek isn't a stall", () => {
        const w = new OriginalStallWatch()
        w.playing(0)
        w.seeking(20_000)
        expect(w.waiting(20_100)).toBe(false)
        expect(w.check(20_100 + LONG_STALL_MS * 2)).toBe(false)
        w.playing(30_000)
        w.seeking(31_000)
        expect(w.waiting(31_000 + SEEK_GRACE_MS - 1)).toBe(false)
        // Later, while playing: a real stall again.
        expect(w.waiting(40_000)).toBe(false)
        expect(w.check(40_000 + LONG_STALL_MS)).toBe(true)
    })
})
