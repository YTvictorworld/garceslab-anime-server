import { describe, expect, it, vi } from "vitest"
import {
    createEpisodeNotFoundCard,
    EPISODE_NOT_FOUND_TEXT,
    isEpisodeNotFoundError,
    showEpisodeNotFound,
    showEpisodeNotFoundForCurrentStart,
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
    it("opens once for the start that failed, and Try again runs the same start", () => {
        const card = createEpisodeNotFoundCard()
        const retry = vi.fn()
        const id = card.beginStart(retry)
        const error = "Failed to select best torrent, no torrents found"

        expect(showEpisodeNotFound(error, id, card)).toBe(true)
        expect(card.state().open).toBe(true)
        expect(card.canRetry()).toBe(true)
        // The HTTP answer of the same failure: no second card, and no toast either.
        expect(showEpisodeNotFound(error, id, card)).toBe(true)
        expect(card.state().id).toBe(1)

        card.tryAgain()
        expect(card.state().open).toBe(false)
        expect(retry).toHaveBeenCalledTimes(1)
    })

    it("OK closes it, and the same failure's late report doesn't open it again", () => {
        const card = createEpisodeNotFoundCard()
        const id = card.beginStart(() => {})
        card.show(id)
        card.close()
        expect(card.state().open).toBe(false)
        expect(card.show(id)).toBe(true)
        expect(card.state().open).toBe(false)
    })

    it("an earlier start's late failure, or one after the start went through, opens nothing", () => {
        const card = createEpisodeNotFoundCard()
        const first = card.beginStart(() => {})
        const second = card.beginStart(() => {})
        expect(card.show(first)).toBe(false)
        card.forgetStart()
        expect(card.show(second)).toBe(false)
        expect(card.show(null)).toBe(false)
        expect(card.state().open).toBe(false)
    })

    it("a failure that isn't 'not found' never opens it", () => {
        const card = createEpisodeNotFoundCard()
        const id = card.beginStart(() => {})
        expect(showEpisodeNotFound("Failed to add torrent, timeout", id, card)).toBe(false)
        expect(card.state().open).toBe(false)
    })

    it("its texts never name a debrid service", () => {
        expect(`${EPISODE_NOT_FOUND_TEXT.title} ${EPISODE_NOT_FOUND_TEXT.body}`).not.toMatch(/torbox|debrid|torrent/i)
    })
})

describe("showEpisodeNotFoundForCurrentStart", () => {
    it("opens the card for the newest start, and its second report (HTTP after the event) shows no toast", () => {
        const card = createEpisodeNotFoundCard()
        expect(showEpisodeNotFoundForCurrentStart("no torrents found", card)).toBe(false) // nothing started here
        card.beginStart(() => {})
        expect(showEpisodeNotFoundForCurrentStart("Failed to select best torrent, no torrents found", card)).toBe(true)
        card.close()
        expect(showEpisodeNotFoundForCurrentStart(axiosError({ error: "no torrents found, please select manually" }), card)).toBe(true)
        expect(card.state().open).toBe(false)
    })
})

describe("forgetStart", () => {
    it("forgets only the start it names: a newer start keeps its card", () => {
        const card = createEpisodeNotFoundCard()
        const first = card.beginStart(() => {})
        const second = card.beginStart(() => {})
        card.forgetStart(first) // the first start's late success
        expect(card.show(second)).toBe(true)

        const third = card.beginStart(() => {})
        card.forgetStart(third) // it went through: a later "not found" (a preload) isn't its
        expect(showEpisodeNotFoundForCurrentStart("no torrents found", card)).toBe(false)
    })
})
