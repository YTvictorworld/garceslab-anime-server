import { describe, expect, it } from "vitest"
import { FORGOTTEN_PAUSE_MS, keepSessionAlive, sessionEndedMessage } from "./session-ended"

const playing = { media: { id: 30 }, episode: { episodeNumber: 2 } }

describe("the server ended this device's viewer session", () => {
    it("another device of the same profile: a plain message (test-server run)", () => {
        expect(sessionEndedMessage({ reason: "replaced", mediaId: 30, episodeNumber: 2 }, playing)).toBe("This profile started playing on another device or browser tab.")
        expect(sessionEndedMessage({ reason: "admin", mediaId: 30, episodeNumber: 2 }, playing)).toBe("This playback was stopped from the server's settings.")
        expect(sessionEndedMessage({ reason: "profile-gone" }, playing)).toBe("This profile was deleted.")
    })

    it("ignored for another episode, nothing playing, or an end already shown", () => {
        expect(sessionEndedMessage({ reason: "replaced", mediaId: 31, episodeNumber: 2 }, playing)).toBeNull()
        expect(sessionEndedMessage({ reason: "replaced", mediaId: 30, episodeNumber: 3 }, playing)).toBeNull()
        expect(sessionEndedMessage({ reason: "replaced" }, null)).toBeNull()
        expect(sessionEndedMessage({ reason: "failed", mediaId: 30, episodeNumber: 2 }, playing)).toBeNull()
        expect(sessionEndedMessage({ reason: "new-session" }, playing)).toBeNull()
        // Expired, not stopped: a paused player or a short drop keeps playing (review of #376).
        expect(sessionEndedMessage({ reason: "idle", mediaId: 30, episodeNumber: 2 }, playing)).toBeNull()
        expect(sessionEndedMessage({ reason: "disconnected", mediaId: 30, episodeNumber: 2 }, playing)).toBeNull()
        expect(sessionEndedMessage(null, playing)).toBeNull()
    })
})

describe("an open player keeps its viewer session alive, but not a forgotten paused tab", () => {
    it("touches while playing and for two hours of pause, then stops", () => {
        expect(keepSessionAlive(false, 123, 1_000)).toEqual({ touch: true, pausedSince: null })
        expect(keepSessionAlive(true, null, 1_000)).toEqual({ touch: true, pausedSince: 1_000 })
        expect(keepSessionAlive(true, 1_000, 1_000 + FORGOTTEN_PAUSE_MS - 1).touch).toBe(true)
        expect(keepSessionAlive(true, 1_000, 1_000 + FORGOTTEN_PAUSE_MS).touch).toBe(false)
        // Playing again starts over.
        expect(keepSessionAlive(false, 1_000, 1_000 + FORGOTTEN_PAUSE_MS * 2)).toEqual({ touch: true, pausedSince: null })
    })
})
