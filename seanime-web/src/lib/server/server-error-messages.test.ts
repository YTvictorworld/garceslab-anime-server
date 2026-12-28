import { describe, expect, it } from "vitest"
import { plainServerErrorMessage, scrubSensitiveText, serverErrorToastText } from "./server-error-messages"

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
            // playback sessions (#100)
            "TRANSCODE_BUSY",
            "SERVER_TOO_HOT",
            "CONVERSION_UNAVAILABLE",
            "SOURCE_EXPIRED",
            "SESSION_ENDED",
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

// The reviewer's sample: a coded error whose detail quotes a debrid link with its token.
const leakySample = "DEBRID_ERROR: Get https://store-031.weur.tb-cdn.st/dl?token=FAKETOKEN failed"

describe("scrubbing coded errors", () => {
    it("scrubs the detail of an unknown code: no link, token or service name", () => {
        const m = plainServerErrorMessage(leakySample)
        expect(m).toBe("Get [link] failed")
        expect(m).not.toMatch(/FAKETOKEN|https?:|tb-cdn|DEBRID_ERROR/)
        expect(plainServerErrorMessage("SOMETHING_NEW: torbox said token=FAKETOKEN")).toBe("The streaming service said token=[hidden]")
    })

    it("scrubs any text", () => {
        expect(scrubSensitiveText("Real-Debrid failed for {{SERVER_URL}}/api/v1/directstream/stream?id=1&token=x"))
            .toBe("the streaming service failed for [link]")
        expect(scrubSensitiveText(null)).toBe("")
        for (const name of ["TorBox", "Premiumize.me", "Offcloud", "Debrid-Link", "AllDebrid"]) {
            expect(scrubSensitiveText(`${name} is slow`), name).toBe("the streaming service is slow")
        }
    })
})

describe("serverErrorToastText (every request's error toast)", () => {
    const noProfile = () => ""

    it("scrubs the reviewer's sample", () => {
        const t = serverErrorToastText({ error: leakySample }, noProfile)
        expect(t).toBe("Get [link] failed")
        expect(t).not.toMatch(/FAKETOKEN|https?:|tb-cdn|DEBRID_ERROR/)
    })

    it("scrubs uncoded and plain-text errors too", () => {
        expect(serverErrorToastText({ error: "torbox: Get https://cdn.example/dl?token=FAKETOKEN: EOF" }, noProfile))
            .toBe("Error: the streaming service: Get [link] EOF")
        expect(serverErrorToastText("Get https://cdn.example/dl?token=FAKETOKEN", noProfile)).toBe("Server Error: Get [link]")
    })

    it("keeps the profile messages and the access refusal messages", () => {
        expect(serverErrorToastText({ error: "PLAYBACK_BUSY" }, () => "busy")).toBe("busy")
        expect(serverErrorToastText({ error: "this action requires either a server password or a trusted local origin" }, noProfile))
            .toMatch(/server password/)
        expect(serverErrorToastText({}, noProfile)).toBe("Unknown error")
    })
})

