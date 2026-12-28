// Garceslab Anime (#100): one request of a kind at a time. A second call while the first is still
// running is dropped (two quality changes, or two starts from a double click, can't both go out:
// a state flag read through React state can be stale between the two calls).

export type SingleFlight = {
    /** Runs fn unless a previous run hasn't finished; returns whether it ran. */
    run: (fn: () => Promise<unknown>) => Promise<boolean>
    readonly busy: boolean
}

export function singleFlight(): SingleFlight {
    let busy = false
    return {
        get busy() { return busy },
        async run(fn) {
            if (busy) return false
            busy = true
            try {
                await fn()
            }
            finally {
                busy = false
            }
            return true
        },
    }
}

/** The wait before retry number attempt (0, 1, …): 2 s doubling, at most 30 s. */
export function backoffDelay(attempt: number): number {
    return Math.min(2000 * 2 ** Math.max(0, attempt), 30_000)
}

/**
 * Waits for a request to settle through its own promise (React Query's mutateAsync), never
 * through a call's callbacks: React Query skips a call's own onSuccess/onError/onSettled when
 * another call of the same hook started meanwhile (the "open externally" action, a restart) or
 * the component unmounted, which would leave a single flight busy for good. The failure is the
 * request's handlers' to report (it is not thrown again); onEnd always runs.
 */
export async function untilSettled(request: () => Promise<unknown>, onEnd?: () => void): Promise<void> {
    try {
        await request()
    }
    catch {
        // reported by the mutation's own handlers
    }
    finally {
        onEnd?.()
    }
}
