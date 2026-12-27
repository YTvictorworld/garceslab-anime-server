// Garceslab Anime (#100, plan §4.4): Auto playing the original (the connection seemed to carry it,
// or its speed wasn't known yet) steps down to a converted tier when the original stalls. A stall
// is the video waiting for data while it plays: two within a minute, or one that lasts 6 s, mean
// the connection doesn't carry the original. Waiting before the video first plays (the start) or
// right after a seek (the new position loads) doesn't count.
//
// Pure (original-stall.test.ts): the player feeds it the video element's events and the time.

/** Two stalls within this long step down. */
export const STALL_WINDOW_MS = 60_000
export const STALLS_TO_STEP_DOWN = 2
/** One stall this long steps down. */
export const LONG_STALL_MS = 6_000
/** Waiting this soon after a seek is the seek's loading, not a stall. */
export const SEEK_GRACE_MS = 3_000

export class OriginalStallWatch {
    private stalls: number[] = []
    private waitingSince: number | null = null
    private ignoreUntil = 0
    private started = false

    /** The video plays (again): the start is over, a stall ended. */
    playing(_now: number) {
        this.started = true
        this.waitingSince = null
    }

    /** A seek: the wait that follows loads the new position. */
    seeking(now: number) {
        this.ignoreUntil = now + SEEK_GRACE_MS
        this.waitingSince = null
    }

    /** The video waits for data. True when the original should step down. */
    waiting(now: number): boolean {
        if (!this.started || now < this.ignoreUntil) return false
        this.waitingSince = now
        this.stalls = this.stalls.filter(t => now - t < STALL_WINDOW_MS)
        this.stalls.push(now)
        return this.stalls.length >= STALLS_TO_STEP_DOWN
    }

    /** Checked every second: true once the current stall has lasted LONG_STALL_MS. */
    check(now: number): boolean {
        return this.waitingSince !== null && now - this.waitingSince >= LONG_STALL_MS
    }
}
