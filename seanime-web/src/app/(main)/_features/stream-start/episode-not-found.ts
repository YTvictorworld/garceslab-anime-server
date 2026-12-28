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
 * main layout. A start says how to run it again (prepareRetry) before it asks the server; when it
 * fails as "not found" the card opens with that. Only the start that sent its request may open
 * the card, so a late failure of an earlier start opens nothing.
 */
export function createEpisodeNotFoundCard() {
    let state: EpisodeNotFoundState = { open: false, id: 0 }
    let nextRetry: (() => void) | null = null
    /** The start that sent its request and may open the card, or null. */
    let armedStart: number | null = null
    let lastStartId = 0
    /** The start the card last opened for: its second failure report (HTTP and event) opens nothing. */
    let shownStart: number | null = null
    let retry: (() => void) | null = null
    const listeners = new Set<() => void>()
    const emit = () => listeners.forEach(listener => listener())

    return {
        /**
         * A new start: forgets the earlier one and remembers how to run this one again. Returns the
         * start's id, for show().
         */
        beginStart(retryFn: (() => void) | null): number {
            lastStartId += 1
            nextRetry = retryFn
            armedStart = lastStartId
            return lastStartId
        },
        /** The id of the newest start (for a failure event that doesn't say which start it is). */
        currentStart: (): number | null => (lastStartId > 0 ? lastStartId : null),
        /**
         * The start went through (or was stopped): a later failure isn't this start's. With an id,
         * only when that start is still the armed one (a newer start keeps its card).
         */
        forgetStart(startId?: number | null) {
            if (startId !== undefined && startId !== armedStart) return
            nextRetry = null
            armedStart = null
        },
        /**
         * Opens the card (once: the HTTP answer and the stream event of one failure both call it),
         * only for the start that is armed. True when the failure is (or was) shown by the card.
         */
        show(startId: number | null): boolean {
            if (startId === null) return false
            if (startId === shownStart) return true
            if (startId !== armedStart) return false
            if (state.open) return true
            shownStart = startId
            armedStart = null
            retry = nextRetry
            state = { open: true, id: state.id + 1 }
            emit()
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
        /** "Try again": closes the card and runs the same start again. */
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
 * For a failed start: when it means "no release of this episode" and it is the armed start, opens
 * the card and answers true (the caller shows no error toast); else false, and the caller keeps
 * its own message.
 */
export function showEpisodeNotFound(
    error: unknown,
    startId: number | null,
    card: EpisodeNotFoundCard = episodeNotFoundCard,
): boolean {
    if (!isEpisodeNotFoundError(error)) return false
    return card.show(startId)
}

/**
 * The same for a failure that doesn't say which start it is (the start request's HTTP error, the
 * stream state event): it is the newest start this tab sent, when one is armed.
 */
export function showEpisodeNotFoundForCurrentStart(error: unknown, card: EpisodeNotFoundCard = episodeNotFoundCard): boolean {
    return showEpisodeNotFound(error, card.currentStart(), card)
}
