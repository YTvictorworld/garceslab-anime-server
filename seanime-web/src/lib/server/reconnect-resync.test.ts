import assert from "node:assert/strict"
import { afterEach, describe, expect, it, test, vi } from "vitest"
import { createReconnectTracker, createResyncScheduler, PLANNED_RECONNECT_MAX_MS, RESYNC_MIN_GAP_MS } from "./reconnect-resync"

test("a forced disconnect and reconnect asks for a re-sync, the first connection doesn't", () => {
    const tracker = createReconnectTracker()
    assert.equal(tracker.update(false), false, "not connected yet")
    assert.equal(tracker.update(true), false, "the first connection loads everything anyway")
    assert.equal(tracker.update(true), false, "no change")
    assert.equal(tracker.update(false), false, "dropped")
    assert.equal(tracker.update(false), false, "still down (retries)")
    assert.equal(tracker.update(true), true, "back: refresh what was missed")
    assert.equal(tracker.update(true), false, "only once per reconnect")
    assert.equal(tracker.update(false), false)
    // Later reconnects re-sync too, once the minimum gap has passed (see the flapping test).
    assert.equal(tracker.update(true, { now: Date.now() + RESYNC_MIN_GAP_MS + 1 }), true, "every reconnect re-syncs")
})

test("a flapping connection re-syncs at most once within the minimum gap", () => {
    const tracker = createReconnectTracker()
    let now = 1_000_000
    assert.equal(tracker.update(true, { now }), false)
    let resyncs = 0
    // Drops and comes back every second for 14 s (the provider's first retry is immediate).
    for (let i = 0; i < 14; i++) {
        now += 500
        tracker.update(false, { now })
        now += 500
        if (tracker.update(true, { now })) resyncs++
    }
    assert.equal(resyncs, 1)
    // After the gap, a new outage re-syncs again.
    now += RESYNC_MIN_GAP_MS
    tracker.update(false, { now })
    now += 4_000
    assert.equal(tracker.update(true, { now }), true)
})

test("the app's own reconnect for a new client id doesn't re-sync, unless it turned into an outage", () => {
    const tracker = createReconnectTracker()
    let now = 2_000_000
    assert.equal(tracker.update(true, { now }), false, "first load")
    tracker.update(false, { now: now + 50 })
    assert.equal(tracker.update(true, { now: now + 120, planned: true }), false, "new client id right after the first load")

    now += 60_000
    tracker.update(false, { now })
    assert.equal(tracker.update(true, { now: now + PLANNED_RECONNECT_MAX_MS + 1, planned: true }), true, "the reopened socket took a real outage to come back")
})

test("a second outage within 15 s of a re-sync gets one re-sync at the end of the gap (review of #122)", () => {
    const tracker = createReconnectTracker()
    let now = 3_000_000
    tracker.update(true, { now })
    tracker.update(false, { now: now + 1_000 })
    now += 6_000
    assert.equal(tracker.update(true, { now }), true, "first outage: re-sync at once")
    const firstResync = now
    assert.equal(tracker.trailingResyncAt(), null)
    // A second outage 5 s later: held back by the gap, but not dropped.
    tracker.update(false, { now: now + 5_000 })
    now += 8_000
    assert.equal(tracker.update(true, { now }), false)
    assert.equal(tracker.trailingResyncAt(), firstResync + RESYNC_MIN_GAP_MS)
    assert.equal(tracker.takeTrailingResync(firstResync + RESYNC_MIN_GAP_MS - 1), false, "not before the gap ends")
    assert.equal(tracker.takeTrailingResync(firstResync + RESYNC_MIN_GAP_MS), true, "one re-sync at the end of the gap")
    assert.equal(tracker.takeTrailingResync(firstResync + RESYNC_MIN_GAP_MS + 1), false, "only once")
    assert.equal(tracker.trailingResyncAt(), null)
})

test("a held-back re-sync waits while the connection is down, and a later reconnect takes its place", () => {
    const tracker = createReconnectTracker()
    let now = 4_000_000
    tracker.update(true, { now })
    tracker.update(false, { now: now + 1_000 })
    now += 2_000
    assert.equal(tracker.update(true, { now }), true)
    const first = now
    tracker.update(false, { now: now + 1_000 })
    assert.equal(tracker.update(true, { now: now + 2_000 }), false)
    tracker.update(false, { now: now + 3_000 })
    // Down when the gap ends: nothing yet.
    assert.equal(tracker.takeTrailingResync(first + RESYNC_MIN_GAP_MS), false)
    // Back after the gap: the reconnect re-syncs at once and clears the held-back one.
    assert.equal(tracker.update(true, { now: first + RESYNC_MIN_GAP_MS + 2_000 }), true)
    assert.equal(tracker.trailingResyncAt(), null)
    assert.equal(tracker.takeTrailingResync(first + RESYNC_MIN_GAP_MS + 5_000), false)
})

describe("the scheduler: a second outage within the gap", () => {
    afterEach(() => {
        vi.useRealTimers()
    })

    it("refreshes at once, then once more at the end of the gap, never twice", () => {
        vi.useFakeTimers()
        vi.setSystemTime(1_000_000)
        const reasons: string[] = []
        const scheduler = createResyncScheduler({ resync: reason => reasons.push(reason) })
        scheduler.update(true) // first connection
        scheduler.update(false)
        scheduler.update(true) // back: refresh now
        expect(reasons).toHaveLength(1)

        vi.advanceTimersByTime(3_000)
        scheduler.update(false)
        scheduler.update(true) // back again within 15 s: held back
        scheduler.update(false)
        scheduler.update(true) // and again: still one refresh due
        expect(reasons).toHaveLength(1)

        vi.advanceTimersByTime(RESYNC_MIN_GAP_MS - 3_000 - 1)
        expect(reasons).toHaveLength(1)
        vi.advanceTimersByTime(2)
        expect(reasons).toHaveLength(2)
        expect(reasons[1]).toMatch(/once more/)

        vi.advanceTimersByTime(RESYNC_MIN_GAP_MS * 3)
        expect(reasons).toHaveLength(2)
    })

    it("the delayed refresh waits for the connection to be up, and dispose cancels it", () => {
        vi.useFakeTimers()
        vi.setSystemTime(1_000_000)
        const reasons: string[] = []
        const scheduler = createResyncScheduler({ resync: reason => reasons.push(reason) })
        scheduler.update(true)
        scheduler.update(false)
        scheduler.update(true)
        scheduler.update(false)
        scheduler.update(true)
        scheduler.update(false) // down when the gap ends
        vi.advanceTimersByTime(RESYNC_MIN_GAP_MS + 1)
        expect(reasons).toHaveLength(1)

        const other = createResyncScheduler({ resync: reason => reasons.push(reason) })
        other.update(true)
        other.update(false)
        other.update(true)
        other.update(false)
        other.update(true)
        other.dispose()
        vi.advanceTimersByTime(RESYNC_MIN_GAP_MS + 1)
        expect(reasons).toHaveLength(2) // only `other`'s immediate refresh
    })
})
