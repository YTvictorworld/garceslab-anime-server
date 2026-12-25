import { describe, expect, it } from "vitest"
import { plainServerErrorMessage } from "./server-error-messages"

describe("plainServerErrorMessage", () => {
    it("explains the media access refusal (a device on the internet, no server password)", () => {
        const m = plainServerErrorMessage("this action requires either a server password or a trusted local origin")
        expect(m).toMatch(/server password/)
        expect(m).not.toMatch(/trusted local origin/)
    })

    it("explains the strict mode refusals", () => {
        expect(plainServerErrorMessage("this action requires a trusted local origin when secure mode is strict")).toMatch(/strict security/)
        expect(plainServerErrorMessage("this action is disabled when secure mode is strict")).toMatch(/strict security/)
    })

    it("maps the stream start and viewer codes the browser can get", () => {
        for (const raw of [
            "STREAM_START_SUPERSEDED: a newer start on this device replaced this one",
            "STREAM_START_SESSION_ENDED: this device's viewing session ended before the start finished",
            "VIEWER_NO_CLIENT_ID",
            "VIEWER_SESSION_NOT_FOUND",
            "PLAYBACK_ACTIVE",
            "TV_UPDATER_UNREACHABLE",
            "SEARCH_RATE_LIMITED",
        ]) {
            const m = plainServerErrorMessage(raw)
            expect(m, raw).toBeTruthy()
            expect(m, raw).not.toMatch(/[A-Z]{3,}_[A-Z_]+/)
        }
    })

    it("never shows an unknown code", () => {
        expect(plainServerErrorMessage("SOMETHING_NEW: the cache is busy")).toBe("The cache is busy")
        expect(plainServerErrorMessage("SOMETHING_NEW")).toBe("The server couldn't do this right now. Try again.")
    })

    it("leaves other errors to the caller", () => {
        expect(plainServerErrorMessage("debridstream: Failed to start stream")).toBeNull()
        expect(plainServerErrorMessage("")).toBeNull()
        expect(plainServerErrorMessage("AniList error")).toBeNull()
    })
})
