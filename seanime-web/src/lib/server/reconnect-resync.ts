/**
 * Garceslab Anime: what the web app refreshes when its live connection to the server comes back. Events sent
 * while it was down are lost (a finished episode, a list change, a stream's state), so on a
 * reconnect, not on the first connection, the key data is read again.
 *
 * Not on every reconnect, though: a flapping connection (the provider retries quickly) would refresh everything again and again. At most one re-sync per RESYNC_MIN_GAP_MS,
 * and none for a reconnect the app made itself right away (the tab entered or left a profile
 * and the socket was reopened), unless that took longer than PLANNED_RECONNECT_MAX_MS.
 *
 * A reconnect held back by the gap isn't dropped (a trailing throttle): one re-sync is due at the
 * end of the gap (`trailingResyncAt`, `takeTrailingResync`), so a second outage within 15 s of a
 * re-sync still gets its events read again, once.
 *
 * Ported from the TV app (src/lib/reconnect-resync.ts, TV #121). Pure, unit-tested in
 * reconnect-resync.test.ts.
 */

/** The shortest time between two re-syncs. */
export const RESYNC_MIN_GAP_MS = 15_000
/** A reconnect the app asked for that is back within this is not an outage. */
export const PLANNED_RECONNECT_MAX_MS = 3_000

export type ReconnectUpdate = {
    /** Defaults to Date.now(). */
    now?: number
    /** The app closed the socket itself to reopen it (a profile switch). */
    planned?: boolean
}

export type ReconnectTracker = {
    /** Feeds the connection state; true when this change is a reconnect that needs a re-sync. */
    update: (connected: boolean, options?: ReconnectUpdate) => boolean
    /** When the re-sync held back by the gap is due, or null when none is. */
    trailingResyncAt: () => number | null
    /** True (once) when the held-back re-sync is due and the connection is up: re-sync now. */
    takeTrailingResync: (now?: number) => boolean
}

export function createReconnectTracker(minGapMs = RESYNC_MIN_GAP_MS): ReconnectTracker {
    let everConnected = false
    let connected = false
    let droppedAt: number | null = null
    let lastResyncAt: number | null = null
    let trailingAt: number | null = null
    return {
        update: (next, options = {}) => {
            const now = options.now ?? Date.now()
            const reconnected = next && !connected && everConnected
            if (!next && connected) droppedAt = now
            if (next) everConnected = true
            connected = next
            if (!reconnected) return false
            const outageMs = droppedAt === null ? 0 : now - droppedAt
            if (options.planned && outageMs < PLANNED_RECONNECT_MAX_MS) return false
            if (lastResyncAt !== null && now - lastResyncAt < minGapMs) {
                trailingAt = lastResyncAt + minGapMs
                return false
            }
            lastResyncAt = now
            trailingAt = null
            return true
        },
        trailingResyncAt: () => trailingAt,
        takeTrailingResync: (now = Date.now()) => {
            if (trailingAt === null || now < trailingAt || !connected) return false
            lastResyncAt = now
            trailingAt = null
            return true
        },
    }
}

export type ResyncScheduler = {
    /** Feeds the live connection's state (every change). */
    update: (connected: boolean) => void
    /** Cancels a held-back re-sync (the app is closing). */
    dispose: () => void
}

/**
 * Runs the tracker: `resync` right away on a reconnect, and once more at the end of the gap for
 * a reconnect the gap held back (a trailing throttle with a timer).
 */
export function createResyncScheduler({
    resync,
    tracker = createReconnectTracker(),
    now = () => Date.now(),
    setTimer = (fn, ms) => setTimeout(fn, ms),
    clearTimer = id => clearTimeout(id as ReturnType<typeof setTimeout>),
}: {
    resync: (reason: string) => void
    tracker?: ReconnectTracker
    now?: () => number
    setTimer?: (fn: () => void, ms: number) => unknown
    clearTimer?: (id: unknown) => void
}): ResyncScheduler {
    let timer: unknown = null
    return {
        update: connected => {
            if (tracker.update(connected, { now: now() })) {
                resync("Live connection is back; refreshing what may have changed meanwhile")
                return
            }
            const dueAt = tracker.trailingResyncAt()
            if (dueAt === null || timer !== null) return
            timer = setTimer(() => {
                timer = null
                if (tracker.takeTrailingResync(now())) resync("Live connection came back again within the gap; refreshing once more")
            }, Math.max(0, dueAt - now()))
        },
        dispose: () => {
            if (timer !== null) clearTimer(timer)
            timer = null
        },
    }
}
