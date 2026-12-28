import { describe, expect, it } from "vitest"
import { LONG_SEEK_WAIT_MS, LONG_STALL_MS, OriginalStallWatch, SEEK_GRACE_MS, START_TIMEOUT_MS, STALL_WINDOW_MS } from "./original-stall"

function started(at = 0) {
    const w = new OriginalStallWatch(at)
    w.playing(at)
    return w
}

describe("Auto's original steps down when it stalls", () => {
    it("two stalls within a minute", () => {
        const w = started()
        expect(w.waiting(10_000)).toBe(false)
        w.playing(11_000)
        expect(w.waiting(10_000 + STALL_WINDOW_MS - 1)).toBe(true)
    })

    it("not two stalls further apart than a minute", () => {
        const w = started()
        expect(w.waiting(10_000)).toBe(false)
        w.playing(11_000)
        expect(w.waiting(10_000 + STALL_WINDOW_MS)).toBe(false)
        w.playing(10_000 + STALL_WINDOW_MS + 500)
        expect(w.check(10_000 + STALL_WINDOW_MS + 500 + LONG_STALL_MS, false)).toBe(false)
    })

    it("one stall that lasts 6 s", () => {
        const w = started()
        expect(w.waiting(5_000)).toBe(false)
        expect(w.check(5_000 + LONG_STALL_MS - 1, false)).toBe(false)
        expect(w.check(5_000 + LONG_STALL_MS, false)).toBe(true)
    })

    it("a short stall that ended doesn't count as a long one", () => {
        const w = started()
        w.waiting(5_000)
        w.playing(6_000)
        expect(w.check(5_000 + LONG_STALL_MS * 2, false)).toBe(false)
    })

    it("a pause during a stall ends it, and nothing counts while paused", () => {
        const w = started()
        w.waiting(5_000)
        expect(w.check(5_000 + LONG_STALL_MS, true)).toBe(false)
        w.pause()
        expect(w.check(5_000 + LONG_STALL_MS * 3, false)).toBe(false)
    })

    it("waiting at the start isn't a stall, but the original not starting after its first data is", () => {
        const w = new OriginalStallWatch(0)
        expect(w.waiting(0)).toBe(false)
        expect(w.waiting(1_000)).toBe(false)
        // A slow first byte from the debrid service: nothing arrived yet, nothing counts.
        expect(w.check(START_TIMEOUT_MS * 3, false)).toBe(false)
        expect(w.mediaArrived).toBe(false)
        w.loaded(40_000)
        expect(w.mediaArrived).toBe(true)
        expect(w.check(40_000 + START_TIMEOUT_MS - 1, false)).toBe(false)
        expect(w.check(40_000 + START_TIMEOUT_MS, true)).toBe(false) // paused (autoplay refused): the person's
        expect(w.check(40_000 + START_TIMEOUT_MS, false)).toBe(true)
    })

    it("waiting right after a seek isn't a stall, unless it lasts 10 s", () => {
        const w = started()
        w.seeking(20_000)
        expect(w.waiting(20_100)).toBe(false)
        expect(w.check(20_100 + LONG_STALL_MS, false)).toBe(false)
        expect(w.check(20_100 + LONG_SEEK_WAIT_MS, false)).toBe(true)

        const v = started()
        v.seeking(31_000)
        expect(v.waiting(31_000 + SEEK_GRACE_MS - 1)).toBe(false)
        v.playing(33_000)
        expect(v.check(31_000 + LONG_SEEK_WAIT_MS * 2, false)).toBe(false)
        // Later, while playing: a real stall again.
        expect(v.waiting(40_000)).toBe(false)
        expect(v.check(40_000 + LONG_STALL_MS, false)).toBe(true)
    })
})
