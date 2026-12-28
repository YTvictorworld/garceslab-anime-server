import { MutationObserver, QueryClient } from "@tanstack/query-core"
import { describe, expect, it, vi } from "vitest"
import { createEpisodeNotFoundCard, type EpisodeNotFoundCard, quietStartRequestError, settleStartRequest } from "./episode-not-found"

/**
 * The start hooks' arm/disarm sequence, run through React Query's own mutation callbacks
 * (query-core, the engine of useMutation): the hook-level onError of useServerMutation (quietError,
 * then the toast) runs before the per-call onSuccess/onError of handle-debrid-stream.ts and
 * handle-torrent-stream.ts (endStart). The websocket reports (the broadcast failure event, the
 * player's abort-open) are called in the orders the server can send them.
 */

const NOT_FOUND = "debridstream: Failed to start stream: no torrents found, please select manually"
const EVENT_NOT_FOUND = "Failed to select best torrent, no torrents found"

function httpError(text: string) {
    return Object.assign(new Error("Request failed with status code 500"), { response: { status: 500, data: { error: text } } })
}

type Vars = { mediaId: number, preload?: boolean }

/** One tab: the start hook (useServerMutation + quietError) and its handler (beginStart/endStart). */
function tab(card: EpisodeNotFoundCard) {
    const client = new QueryClient()
    const toasts: string[] = []
    const quietError = quietStartRequestError(card)
    const settled = settleStartRequest(card)
    let answer: (() => Promise<boolean>) = async () => true
    const observer = new MutationObserver<boolean, Error, Vars>(client, {
        mutationFn: () => answer(),
        // useServerMutation's onError: quietError first, else the toast.
        onError: (error, variables) => {
            if (quietError(error, variables)) return
            toasts.push(error.message)
        },
        // useServerMutation's onSettled: `settled` (the hooks pass settleStartRequest).
        onSettled: (_data, _error, variables) => settled(variables),
    })
    // useMutation subscribes to its observer; query-core only runs the per-call callbacks of a
    // subscribed observer.
    const unsubscribe = observer.subscribe(() => {})
    return {
        toasts,
        /** The component that started it unmounted: React Query skips the per-call callbacks. */
        unmount: () => unsubscribe(),
        /** handleStreamSelection: registers the start (not a preload) and settles it on the answer. */
        async start(variables: Vars, result: () => Promise<boolean>, onAnswer?: () => void, beforeAnswer?: () => void) {
            answer = async () => {
                beforeAnswer?.()
                return result()
            }
            const startId = variables.preload ? null : card.beginStart(() => void this.start(variables, result), variables)
            await observer.mutate(variables, {
                onSuccess: () => card.endStart(startId),
                onError: () => card.endStart(startId),
            }).catch(() => {})
            onAnswer?.()
        },
        /** The play pill's debrid-stream-state "failed" listener. */
        broadcastFailed(message: string) {
            if (!card.reportBroadcastFailure(message)) toasts.push(message)
        },
    }
}

describe("stream start reports, in the server's orders", () => {
    it("abort-open, then the broadcast event, then the HTTP error: one card, no toast", async () => {
        const card = createEpisodeNotFoundCard()
        const t = tab(card)
        await t.start({ mediaId: 1 }, async () => {
            // The server sends these before the start's HTTP answer.
            expect(card.reportAbortOpen(NOT_FOUND)).toBe(true)
            t.broadcastFailed(EVENT_NOT_FOUND)
            throw httpError(NOT_FOUND)
        })
        expect(card.state()).toEqual({ open: true, id: 1 })
        expect(t.toasts).toEqual([])
    })

    it("the broadcast event before the HTTP error (no browser player): the card opens on the HTTP error, no toast", async () => {
        const card = createEpisodeNotFoundCard()
        const t = tab(card)
        await t.start({ mediaId: 1 }, async () => {
            t.broadcastFailed(EVENT_NOT_FOUND)
            expect(card.state().open).toBe(false) // the broadcast never opens it
            throw httpError(NOT_FOUND)
        })
        expect(card.state().open).toBe(true)
        expect(t.toasts).toEqual([])
        expect(card.canRetry()).toBe(true)
    })

    it("a start that failed another way is disarmed: another viewer's later failure opens nothing here", async () => {
        const card = createEpisodeNotFoundCard()
        const a = tab(card)
        await a.start({ mediaId: 1 }, async () => {
            throw httpError("LANES_FULL: All 3 viewing slots are in use")
        })
        expect(a.toasts).toHaveLength(1) // its own toast, as before
        // Profile B (another tab, another card) fails "not found": the broadcast reaches A's tab too.
        a.broadcastFailed(EVENT_NOT_FOUND)
        expect(card.reportAbortOpen(NOT_FOUND)).toBe(false) // and abort-open would never reach A anyway
        expect(card.state().open).toBe(false)
        expect(card.canRetry()).toBe(false)
    })

    it("a start that went through is disarmed: a later broadcast 'not found' opens nothing", async () => {
        const card = createEpisodeNotFoundCard()
        const a = tab(card)
        await a.start({ mediaId: 1 }, async () => true)
        a.broadcastFailed(EVENT_NOT_FOUND)
        expect(card.state().open).toBe(false)
        expect(a.toasts).toEqual([EVENT_NOT_FOUND]) // another viewer's failure: shown as before, not as this tab's card
    })

    it("a prepared next episode (preload) that finds nothing never opens the card and keeps its toast", async () => {
        const card = createEpisodeNotFoundCard()
        const t = tab(card)
        await t.start({ mediaId: 1 }, async () => true) // the episode playing now
        await t.start({ mediaId: 1, preload: true }, async () => {
            throw httpError(NOT_FOUND)
        })
        expect(card.state().open).toBe(false)
        expect(t.toasts).toHaveLength(1)
    })

    it("Try again runs the same start; its second failure opens the card again", async () => {
        const card = createEpisodeNotFoundCard()
        const t = tab(card)
        const fail = vi.fn(async () => {
            throw httpError(NOT_FOUND)
        })
        await t.start({ mediaId: 1 }, fail)
        expect(card.state()).toEqual({ open: true, id: 1 })
        card.tryAgain()
        await vi.waitFor(() => expect(card.state()).toEqual({ open: true, id: 2 }))
        expect(fail).toHaveBeenCalledTimes(2)
        expect(t.toasts).toEqual([])
    })

    it("a start whose component unmounted before the answer is still disarmed (the hook's own onSettled)", async () => {
        const card = createEpisodeNotFoundCard()
        const a = tab(card)
        await a.start({ mediaId: 1 }, async () => {
            throw httpError("PLAYBACK_BUSY")
        }, undefined, () => a.unmount())
        expect(card.reportAbortOpen(NOT_FOUND)).toBe(false)
        a.broadcastFailed(EVENT_NOT_FOUND)
        expect(card.state().open).toBe(false)
        expect(card.canRetry()).toBe(false)
    })
})
