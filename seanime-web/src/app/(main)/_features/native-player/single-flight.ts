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
