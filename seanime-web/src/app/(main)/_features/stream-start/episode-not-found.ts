import { rawServerErrorText, serverErrorCode } from "./stream-start-errors"

/**
 * Garceslab Anime: the friendly card shown when a stream start fails because no release of the
 * episode exists (auto-select found nothing). Other failures (sign-in, the service down, a
 * cancelled or replaced start) keep their own messages. The same rules as the TV app
 * (episode-not-found.ts there), never the service's name.
 *
 * Pure (no React), so vitest can load it (episode-not-found.test.ts).
 */

export const EPISODE_NOT_FOUND_TEXT = {
    title: "Sorry, we couldn't find this episode",
    body: "It isn't on our servers yet. Try again later or pick another episode.",
} as const

/**
 * Codes a server may send for "no release of this episode". The server doesn't send one yet (it
 * answers 500 with a text); a code, when present, decides on its own.
 */
export const EPISODE_NOT_FOUND_ERROR_CODES: readonly string[] = ["NO_RELEASES_FOUND", "NO_TORRENTS_FOUND"]

/**
 * The server's texts for this case: auto-select's "no torrents found" (as is, "... with any
 * resolution", "..., please select manually"), wrapped as "Failed to select best torrent, ..." in
 * the stream state event or "debridstream: Failed to start stream: ..." in the HTTP answer.
 */
const NO_RELEASES_TEXT = /\bno torrents found\b/i

/** Whether a failed stream start (an HTTP error, an event's text, an Error) means "no release of this episode". */
export function isEpisodeNotFoundError(error: unknown): boolean {
    const code = serverErrorCode(error)
    if (code) return EPISODE_NOT_FOUND_ERROR_CODES.includes(code)
    return NO_RELEASES_TEXT.test(rawServerErrorText(error))
}

export type EpisodeNotFoundState = { open: boolean; id: number }

/**
 * The card's state, shared by everything that starts a stream and the one card mounted in the
 * main layout.
 *
 * Who may OPEN it (only reports meant for this tab):
 * - the start request's own HTTP error (reportStartRequestError, with the request React Query
 *   passes back, so a prepared next episode, which isn't registered, never opens it);
 * - the browser player's "abort-open", which the server sends only to the starting client
 *   (reportAbortOpen);
 * - the release search for the episode coming back empty (showSearchEmpty).
 * The "debrid-stream-state" failure event goes to every client (it carries no client id), so it
 * may only keep the error toast away while this tab's start is in flight or its card is shown
 * (reportBroadcastFailure); it never opens the card.
 *
 * A start is armed from its request until its answer (endStart, on success and on error), so a
 * start that failed another way (lanes full, network error, cancelled) can't be revived later.
 */
export function createEpisodeNotFoundCard() {
    let state: EpisodeNotFoundState = { open: false, id: 0 }
    let nextRetry: (() => void) | null = null
    /** The start in flight that may open the card, or null. */
    let armedStart: number | null = null
    let lastStartId = 0
    /** The start the card last opened for: its other failure reports open nothing and show no toast. */
    let shownStart: number | null = null
    /** Each start request (the variables object React Query passes back to onError) and its start. */
    const requests = new WeakMap<object, number>()
    let retry: (() => void) | null = null
    const listeners = new Set<() => void>()
    const emit = () => listeners.forEach(listener => listener())

    function open(retryFn: (() => void) | null) {
        retry = retryFn
        state = { open: true, id: state.id + 1 }
        emit()
    }

    /** Opens the card for an armed start (once); true when the failure is, or was, shown by it. */
    function show(startId: number | null): boolean {
        if (startId === null) return false
        if (startId === shownStart) return true
        if (startId !== armedStart) return false
        if (state.open) return true
        shownStart = startId
        armedStart = null
        const fn = nextRetry
        nextRetry = null
        open(fn)
        return true
    }

    return {
        /**
         * A new start of this tab: forgets the earlier one and remembers how to run this one again.
         * `request` is the variables object sent with it, to find the start from its HTTP error.
         */
        beginStart(retryFn: (() => void) | null, request?: object): number {
            lastStartId += 1
            nextRetry = retryFn
            armedStart = lastStartId
            if (request) requests.set(request, lastStartId)
            return lastStartId
        },
        /** The start's answer came (success or error): it can't open the card any more. */
        endStart(startId: number | null) {
            if (startId === null || startId !== armedStart) return
            nextRetry = null
            armedStart = null
        },
        /**
         * The start request settled (useServerMutation's own onSettled, which React Query runs
         * even when the per-call callbacks are skipped: the component unmounted, or a newer call
         * of the same hook): disarms the start registered with this request.
         */
        endStartFor(request: unknown) {
            if (typeof request !== "object" || request === null) return
            const startId = requests.get(request)
            if (startId !== undefined) this.endStart(startId)
        },
        /** The start request's HTTP error (client-scoped): opens the card for its start. */
        reportStartRequestError(error: unknown, request: unknown): boolean {
            if (!isEpisodeNotFoundError(error)) return false
            const startId = typeof request === "object" && request !== null ? requests.get(request) ?? null : null
            return show(startId)
        },
        /** The browser player's abort-open (sent only to the starting client): opens the card for the start in flight. */
        reportAbortOpen(reason: unknown): boolean {
            if (!isEpisodeNotFoundError(reason)) return false
            if (armedStart !== null) return show(armedStart)
            return lastStartId > 0 && shownStart === lastStartId
        },
        /**
         * The debrid-stream-state failure event (sent to every client): true (no toast) only when
         * this tab's newest start is in flight or its card is shown. Never opens the card.
         */
        reportBroadcastFailure(message: unknown): boolean {
            if (!isEpisodeNotFoundError(message) || lastStartId === 0) return false
            return armedStart === lastStartId || shownStart === lastStartId
        },
        /** The release search for the episode came back empty: the card, with "Try again" searching again. */
        showSearchEmpty(retryFn: (() => void) | null): boolean {
            if (state.open) return false
            open(retryFn)
            return true
        },
        canRetry: () => state.open && retry !== null,
        /** OK, Escape. */
        close() {
            if (!state.open) return
            state = { open: false, id: state.id }
            retry = null
            emit()
        },
        /** "Try again": closes the card and runs the same start (or search) again. */
        tryAgain() {
            const fn = retry
            if (!state.open) return
            state = { open: false, id: state.id }
            retry = null
            emit()
            fn?.()
        },
        state: (): EpisodeNotFoundState => state,
        subscribe(listener: () => void): () => void {
            listeners.add(listener)
            return () => {
                listeners.delete(listener)
            }
        },
    }
}

export type EpisodeNotFoundCard = ReturnType<typeof createEpisodeNotFoundCard>

/** The app's one card. */
export const episodeNotFoundCard: EpisodeNotFoundCard = createEpisodeNotFoundCard()

/**
 * Whether the release search for the episode came back empty for good: answered (not loading,
 * not failed, not retrying) with no release, in a streaming release list, for the episode itself.
 * A query typed by the viewer can be misspelt and a resolution filter can hide releases, so those
 * keep the list's own "no results" text (the TV app's isEpisodeSearchEmpty).
 */
export type EpisodeSearchState = {
    streaming: boolean
    answered: boolean
    fetching: boolean
    failed: boolean
    count: number
    /** The query the shown results were searched with (the debounced one, not the input's text). */
    typedQuery: string
    resolution: string
    /**
     * The viewer changed the query or the episode and the search hasn't run with it yet (the
     * input is debounced): the results shown are the previous search's.
     */
    typing: boolean
}

export function isEpisodeSearchEmpty(search: EpisodeSearchState): boolean {
    return search.streaming && search.answered && !search.typing && !search.fetching && !search.failed && search.count === 0
        && search.typedQuery.trim() === "" && search.resolution.trim() === ""
}

/**
 * When an empty search opens the card: once per search (its key: the variables it ran with), and
 * once more after each "Try again" (rearm), even when the new answer is the same object (React
 * Query keeps the reference of an identical answer). The automatic retries of an airing show's
 * empty search don't reopen it.
 */
export function createSearchEmptyGate() {
    let lastKey: string | null = null
    let armed = false
    return {
        /** True when the card should open now for this search state. */
        check(search: EpisodeSearchState & { searchKey: string }): boolean {
            if (search.searchKey !== lastKey) {
                lastKey = search.searchKey
                armed = true
            }
            if (!armed || !isEpisodeSearchEmpty(search)) return false
            armed = false
            return true
        },
        /** "Try again" searches again: its answer may open the card again. */
        rearm() {
            armed = true
        },
    }
}

/** The start hooks' useServerMutation `settled`: disarms the start of this request. */
export function settleStartRequest(card: EpisodeNotFoundCard = episodeNotFoundCard) {
    return (variables: unknown): void => card.endStartFor(variables)
}

/**
 * The start hooks' `quietError` (useServerMutation, api/hooks): the start request's HTTP error
 * opens the card for the start registered with these variables, and then no error toast shows.
 * React Query passes the same variables object to onError, so a request that wasn't registered (a
 * prepared next episode) never opens it.
 */
export function quietStartRequestError(card: EpisodeNotFoundCard = episodeNotFoundCard) {
    return (error: unknown, variables: unknown): boolean => card.reportStartRequestError(error, variables)
}
