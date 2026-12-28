// Garceslab Anime (#100, plan §4.4): Auto playing the original (the connection seemed to carry it,
// or its speed wasn't known yet) steps down to a converted tier when the original stalls. A stall
// is the video waiting for data while it plays: two within a minute, or one that lasts 6 s, mean
// the connection doesn't carry the original. Waiting right after a seek (the new position loads)
// doesn't count unless it lasts 10 s; the original not starting within 12 s of its first data
// counts. A pause
// ends a stall (a paused video isn't stalling).
//
// Pure (original-stall.test.ts): the player feeds it the video element's events and the time.

/** Two stalls within this long step down. */
export const STALL_WINDOW_MS = 60_000
export const STALLS_TO_STEP_DOWN = 2
/** One stall this long steps down. */
export const LONG_STALL_MS = 6_000
/** Waiting this soon after a seek is the seek's loading, not a stall... */
export const SEEK_GRACE_MS = 3_000
/** ...unless the new position takes this long to load. */
export const LONG_SEEK_WAIT_MS = 10_000
/**
 * The original not playing this long after its first data arrived (loadedmetadata) steps down.
 * Counted from the first data, not from the player opening: a slow first byte from the debrid
 * service isn't the connection being too slow for the original (review of #376).
 */
export const START_TIMEOUT_MS = 12_000

export class OriginalStallWatch {
    private stalls: number[] = []
    private waitingSince: number | null = null
    private seekWaitSince: number | null = null
    private ignoreUntil = 0
    private started = false
    private loadedAt: number | null = null

    constructor(_now: number) {}

    /** The video's first data arrived (loadedmetadata): the start timeout counts from here. */
    loaded(now: number) {
        this.loadedAt ??= now
    }

    /** Whether any of the original's data arrived (a stall says something about the connection then). */
    get mediaArrived(): boolean {
        return this.started || this.loadedAt !== null
    }

    /** The video plays (again): the start is over, a stall ended. */
    playing(_now: number) {
        this.started = true
        this.waitingSince = null
        this.seekWaitSince = null
    }

    /** The video was paused: a stall in progress ends (it isn't the connection's). */
    pause() {
        this.waitingSince = null
        this.seekWaitSince = null
    }

    /** A seek: the wait that follows loads the new position. */
    seeking(now: number) {
        this.ignoreUntil = now + SEEK_GRACE_MS
        this.waitingSince = null
        this.seekWaitSince = null
    }

    /** The video waits for data. True when the original should step down. */
    waiting(now: number): boolean {
        if (!this.started) return false
        if (now < this.ignoreUntil) {
            this.seekWaitSince ??= now
            return false
        }
        this.waitingSince = now
        this.stalls = this.stalls.filter(t => now - t < STALL_WINDOW_MS)
        this.stalls.push(now)
        return this.stalls.length >= STALLS_TO_STEP_DOWN
    }

    /**
     * Checked every second: true once the current stall has lasted LONG_STALL_MS, a seek's wait
     * LONG_SEEK_WAIT_MS, or the original hasn't started within START_TIMEOUT_MS. Nothing counts
     * while the video is paused.
     */
    check(now: number, paused: boolean): boolean {
        if (paused) return false
        if (!this.started) return this.loadedAt !== null && now - this.loadedAt >= START_TIMEOUT_MS
        if (this.seekWaitSince !== null && now - this.seekWaitSince >= LONG_SEEK_WAIT_MS) return true
        return this.waitingSince !== null && now - this.waitingSince >= LONG_STALL_MS
    }
}
