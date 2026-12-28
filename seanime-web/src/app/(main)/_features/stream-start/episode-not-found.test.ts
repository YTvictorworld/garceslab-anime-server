import { describe, expect, it, vi } from "vitest"
import {
    createEpisodeNotFoundCard,
    EPISODE_NOT_FOUND_TEXT,
    isEpisodeNotFoundError,
    createSearchEmptyGate,
    isEpisodeSearchEmpty,
} from "./episode-not-found"

function axiosError(data: unknown) {
    return Object.assign(new Error("Request failed with status code 500"), { response: { status: 500, data } })
}

describe("isEpisodeNotFoundError", () => {
    it("matches the server's no release texts, from the HTTP answer and the stream event", () => {
        expect(isEpisodeNotFoundError(axiosError({ error: "debridstream: Failed to start stream: no torrents found, please select manually" }))).toBe(true)
        expect(isEpisodeNotFoundError("Failed to select best torrent, no torrents found")).toBe(true)
        expect(isEpisodeNotFoundError(axiosError({ error: "x", errorCode: "NO_RELEASES_FOUND" }))).toBe(true)
    })

    it("leaves other failures to their own messages", () => {
        expect(isEpisodeNotFoundError(axiosError({ error: "Failed to add torrent, the service isn't answering" }))).toBe(false)
        expect(isEpisodeNotFoundError(axiosError({ error: "STREAM_START_SUPERSEDED: replaced" }))).toBe(false)
        // A code decides on its own, even when the text says "no torrents found".
        expect(isEpisodeNotFoundError(axiosError({ error: "no torrents found", errorCode: "DEBRID_ERROR" }))).toBe(false)
        expect(isEpisodeNotFoundError(null)).toBe(false)
    })
})

describe("the episode not found card", () => {
    const notFound = "debridstream: Failed to start stream: no torrents found, please select manually"

    it("the start request's HTTP error opens it once for that start, and Try again runs the same start", () => {
        const card = createEpisodeNotFoundCard()
        const retry = vi.fn()
        const request = { mediaId: 1 }
        card.beginStart(retry, request)

        expect(card.reportStartRequestError(axiosError({ error: notFound }), request)).toBe(true)
        expect(card.state().open).toBe(true)
        expect(card.canRetry()).toBe(true)
        expect(card.reportStartRequestError(axiosError({ error: notFound }), request)).toBe(true)
        expect(card.state().id).toBe(1)

        card.tryAgain()
        expect(card.state().open).toBe(false)
        expect(retry).toHaveBeenCalledTimes(1)
    })

    it("OK closes it, and the same failure's late report doesn't open it again", () => {
        const card = createEpisodeNotFoundCard()
        const request = {}
        card.beginStart(() => {}, request)
        card.reportStartRequestError(notFound, request)
        card.close()
        expect(card.reportStartRequestError(notFound, request)).toBe(true)
        expect(card.reportAbortOpen(notFound)).toBe(true)
        expect(card.state().open).toBe(false)
    })

    it("an unregistered request (a prepared next episode) or an earlier start never opens it", () => {
        const card = createEpisodeNotFoundCard()
        const first = {}
        card.beginStart(() => {}, first)
        card.beginStart(() => {}, {})
        expect(card.reportStartRequestError(notFound, {})).toBe(false)
        expect(card.reportStartRequestError(notFound, undefined)).toBe(false)
        expect(card.reportStartRequestError(notFound, first)).toBe(false)
        expect(card.state().open).toBe(false)
    })

    it("a start that got its answer (success or another failure) can't open it later", () => {
        const card = createEpisodeNotFoundCard()
        const request = {}
        const id = card.beginStart(() => {}, request)
        card.endStart(id)
        expect(card.reportStartRequestError(notFound, request)).toBe(false)
        expect(card.reportAbortOpen(notFound)).toBe(false)
        expect(card.reportBroadcastFailure(notFound)).toBe(false)
        expect(card.state().open).toBe(false)
    })

    it("endStart of an earlier start leaves the newer one armed", () => {
        const card = createEpisodeNotFoundCard()
        const first = card.beginStart(() => {}, {})
        const second = {}
        card.beginStart(() => {}, second)
        card.endStart(first)
        expect(card.reportStartRequestError(notFound, second)).toBe(true)
    })

    it("the broadcast failure event never opens it, and keeps the toast away only for this tab's start", () => {
        const card = createEpisodeNotFoundCard()
        expect(card.reportBroadcastFailure("Failed to select best torrent, no torrents found")).toBe(false) // nothing started here
        card.beginStart(() => {}, {})
        expect(card.reportBroadcastFailure("Failed to select best torrent, no torrents found")).toBe(true) // its request will open the card
        expect(card.state().open).toBe(false)
        expect(card.reportBroadcastFailure("Failed to add torrent, timeout")).toBe(false)
    })

    it("abort-open (sent only to the starting client) opens it for the start in flight", () => {
        const card = createEpisodeNotFoundCard()
        expect(card.reportAbortOpen(notFound)).toBe(false)
        card.beginStart(() => {}, {})
        expect(card.reportAbortOpen("Failed to add torrent, timeout")).toBe(false)
        expect(card.reportAbortOpen(notFound)).toBe(true)
        expect(card.state().open).toBe(true)
    })

    it("an empty release search opens it with its own Try again, once while it shows", () => {
        const card = createEpisodeNotFoundCard()
        const search = vi.fn()
        expect(card.showSearchEmpty(search)).toBe(true)
        expect(card.showSearchEmpty(() => {})).toBe(false)
        card.tryAgain()
        expect(search).toHaveBeenCalledTimes(1)
    })

    it("its texts never name a debrid service", () => {
        expect(`${EPISODE_NOT_FOUND_TEXT.title} ${EPISODE_NOT_FOUND_TEXT.body}`).not.toMatch(/torbox|debrid|torrent/i)
    })
})

describe("isEpisodeSearchEmpty", () => {
    const base = { streaming: true, answered: true, fetching: false, failed: false, count: 0, typedQuery: "", resolution: "", typing: false }
    it("is true only for an answered, empty search for the episode itself", () => {
        expect(isEpisodeSearchEmpty(base)).toBe(true)
        expect(isEpisodeSearchEmpty({ ...base, count: 1 })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, fetching: true })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, failed: true })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, answered: false })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, typedQuery: "frieren" })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, resolution: "1080" })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, streaming: false })).toBe(false)
        expect(isEpisodeSearchEmpty({ ...base, typing: true })).toBe(false)
    })
})

describe("createSearchEmptyGate (the release list's empty search)", () => {
    const answered = { streaming: true, answered: true, fetching: false, failed: false, count: 0, typedQuery: "", resolution: "", typing: false }

    it("clearing a misspelt query doesn't open the card over that query's empty result", () => {
        const gate = createSearchEmptyGate()
        // The search for "frierne" came back empty: a typed query, so no card.
        expect(gate.check({ ...answered, searchKey: "q=frierne", typedQuery: "frierne" })).toBe(false)
        // The viewer cleared the box; the debounced search hasn't run yet: still the old results.
        expect(gate.check({ ...answered, searchKey: "q=frierne", typedQuery: "frierne", typing: true })).toBe(false)
        // The search without a query runs, then answers with releases: no card.
        expect(gate.check({ ...answered, searchKey: "q=", fetching: true })).toBe(false)
        expect(gate.check({ ...answered, searchKey: "q=", count: 4 })).toBe(false)
    })

    it("switching the episode away and back within the debounce doesn't open it over stale data", () => {
        const gate = createSearchEmptyGate()
        expect(gate.check({ ...answered, searchKey: "ep=3", count: 5 })).toBe(false)
        expect(gate.check({ ...answered, searchKey: "ep=3", count: 5, typing: true })).toBe(false)
        expect(gate.check({ ...answered, searchKey: "ep=3", count: 5 })).toBe(false)
    })

    it("opens once per empty search, again after Try again even with the same answer, not on automatic retries", () => {
        const gate = createSearchEmptyGate()
        const empty = { ...answered, searchKey: "ep=12" }
        expect(gate.check({ ...empty, fetching: true })).toBe(false)
        expect(gate.check(empty)).toBe(true)
        expect(gate.check(empty)).toBe(false) // re-render
        expect(gate.check({ ...empty, fetching: true })).toBe(false) // an airing show's automatic retry
        expect(gate.check(empty)).toBe(false)
        gate.rearm() // Try again
        expect(gate.check({ ...empty, fetching: true })).toBe(false)
        expect(gate.check(empty)).toBe(true)
        expect(gate.check({ ...empty, searchKey: "ep=13" })).toBe(true) // another search
    })
})
