/**
 * Garceslab Anime: the "Up next" countdown's timer. It ticks once a second on
 * its own, whatever the player does: the player renders several times a
 * second while the video plays, so a 1-second timeout kept in a render effect
 * would be cleared before it fired (the TV app's bug #94). Re-renders only
 * swap the function `onDone` calls. Free of React so it can be unit tested.
 */

export type CountdownState = { remaining: number, total: number }

export type CountdownTimers = {
    setTimeout: (callback: () => void, ms: number) => unknown
    clearTimeout: (handle: unknown) => void
}

export type UpNextCountdown = {
    /** Starts counting down from `total` seconds; a countdown already running keeps going. */
    start: (total: number) => void
    /** Stops (cancelled, another episode, the card went away) without calling `onDone`. */
    stop: () => void
    state: () => CountdownState | null
    /** What runs when the countdown reaches 0: the latest function wins. */
    setOnDone: (onDone: () => void) => void
    /** Hears every change of the state (start, each tick, stop, done). */
    setOnChange: (onChange: (state: CountdownState | null) => void) => void
}

const defaultTimers: CountdownTimers = {
    setTimeout: (callback, ms) => setTimeout(callback, ms),
    clearTimeout: handle => clearTimeout(handle as ReturnType<typeof setTimeout>),
}

export function createUpNextCountdown(timers: CountdownTimers = defaultTimers): UpNextCountdown {
    let state: CountdownState | null = null
    let handle: unknown = null
    let onDone: () => void = () => {}
    let onChange: (state: CountdownState | null) => void = () => {}

    const set = (next: CountdownState | null) => {
        state = next
        onChange(state)
    }
    const clear = () => {
        if (handle !== null) timers.clearTimeout(handle)
        handle = null
    }
    const schedule = () => {
        handle = timers.setTimeout(() => {
            handle = null
            if (!state) return
            const remaining = state.remaining - 1
            if (remaining <= 0) {
                set(null)
                onDone()
                return
            }
            set({ ...state, remaining })
            schedule()
        }, 1000)
    }

    return {
        start: (total) => {
            if (state) return
            if (total <= 0) {
                onDone()
                return
            }
            set({ remaining: total, total })
            schedule()
        },
        stop: () => {
            clear()
            if (state) set(null)
        },
        state: () => state,
        setOnDone: (next) => {
            onDone = next
        },
        setOnChange: (next) => {
            onChange = next
        },
    }
}
