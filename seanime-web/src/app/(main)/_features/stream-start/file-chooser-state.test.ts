import { describe, expect, it } from "vitest"
import {
    canPlayAnyway,
    FILE_LIST_ERROR_FALLBACK,
    FILE_LIST_PENDING_FALLBACK,
    fileChooserErrorText,
    fileChooserProblem,
    fileChooserProblemTitle,
    fileChooserRetry,
    NO_VIDEO_FILES_MESSAGE,
} from "./file-chooser-state"

/** How the web gets a failed request: an Axios error with the server's body in response.data. */
function axiosError(status: number, data: unknown) {
    return Object.assign(new Error(`Request failed with status code ${status}`), { response: { status, data } })
}

const pendingText = "This release isn't cached at the debrid service yet, so its file list couldn't be read in time. Use auto-select or start it without picking a file: the episode's file is chosen once its files are known."

describe("fileChooserProblem", () => {
    it("shows nothing while loading or when there are files", () => {
        expect(fileChooserProblem({ isLoading: true, previews: undefined, error: null })).toBeNull()
        expect(fileChooserProblem({ isLoading: false, previews: [{ path: "a.mkv" }], error: null })).toBeNull()
    })

    it("says the release has no video file for an empty list", () => {
        expect(fileChooserProblem({ isLoading: false, previews: [], error: null })).toEqual({ kind: "empty", message: NO_VIDEO_FILES_MESSAGE })
        expect(fileChooserProblem({ isLoading: false, previews: undefined, error: null })?.kind).toBe("empty")
    })

    it("explains a release that isn't ready and offers to play it anyway (debrid)", () => {
        const error = axiosError(500, {
            error: pendingText,
            errorCode: "FILE_LIST_PENDING",
            retryable: true,
            details: { canStartWithoutFile: true },
        })
        const problem = fileChooserProblem({ isLoading: false, previews: undefined, error })!
        expect(problem).toEqual({ kind: "pending", message: pendingText, canStartWithoutFile: true, retryable: true })
        expect(canPlayAnyway(problem)).toBe(true)
        expect(fileChooserRetry(problem, false)).toBe("ready")
        expect(fileChooserRetry(problem, true)).toBe("retrying")
        expect(fileChooserProblemTitle(problem)).toBe("This release isn't ready yet")
    })

    it("doesn't offer Play anyway when the server says a start would wait for the same list (torrent streaming)", () => {
        const error = axiosError(500, { error: "", errorCode: "FILE_LIST_PENDING", retryable: true, details: { canStartWithoutFile: false } })
        const problem = fileChooserProblem({ isLoading: false, previews: undefined, error })!
        expect(problem).toMatchObject({ kind: "pending", message: FILE_LIST_PENDING_FALLBACK, canStartWithoutFile: false })
        expect(canPlayAnyway(problem)).toBe(false)
        expect(fileChooserRetry(problem, false)).toBe("ready")
    })

    it("treats a missing or malformed details object as no Play anyway", () => {
        const error = axiosError(500, { error: "x", errorCode: "FILE_LIST_PENDING", details: ["canStartWithoutFile"] })
        expect(canPlayAnyway(fileChooserProblem({ isLoading: false, previews: undefined, error })!)).toBe(false)
    })

    it("shows the server's text for other failures, with Retry only when retryable", () => {
        const down = fileChooserProblem({
            isLoading: false, previews: undefined,
            error: axiosError(500, { error: "The debrid service isn't answering. Try again in a moment.", errorCode: "DEBRID_ERROR", retryable: true }),
        })!
        expect(down).toEqual({ kind: "error", message: "The debrid service isn't answering. Try again in a moment.", retryable: true })
        expect(fileChooserRetry(down, false)).toBe("ready")

        const signedOut = fileChooserProblem({
            isLoading: false, previews: undefined,
            error: axiosError(500, { error: "The debrid service isn't signed in.", errorCode: "DEBRID_ERROR", retryable: false }),
        })!
        expect(fileChooserRetry(signedOut, false)).toBe("hidden")
        expect(canPlayAnyway(signedOut)).toBe(false)
    })

    it("an older answer without a code or retryable still offers Retry, and an empty text gets the fallback", () => {
        const problem = fileChooserProblem({ isLoading: false, previews: undefined, error: axiosError(500, { error: "" }) })!
        expect(problem).toEqual({ kind: "error", message: FILE_LIST_ERROR_FALLBACK, retryable: true })
        expect(fileChooserRetry({ kind: "empty", message: "" }, false)).toBe("hidden")
    })

    it("never shows a debrid service's name, a link or a token from the server's text", () => {
        for (const text of [
            "TorBox couldn't read the metadata",
            "Real-Debrid: rate limited",
            "failed: https://example.invalid/dl?token=abc123",
            "AllDebrid answered key=secretvalue",
        ]) {
            const problem = fileChooserProblem({ isLoading: false, previews: undefined, error: axiosError(500, { error: text, errorCode: "DEBRID_ERROR" }) })!
            expect(problem.message, text).not.toMatch(/torbox|real-?debrid|all-?debrid|https?:|abc123|secretvalue/i)
        }
    })
})

describe("fileChooserErrorText (the error kind, worded like the web's toasts)", () => {
    const profileMessage = (err: string) => err.startsWith("PROFILE_REQUIRED") ? "Choose a profile first."
        : err.startsWith("LANES_FULL") ? "All 3 viewing slots are in use. Try again when someone stops watching." : ""

    it("never shows a raw code: profile and lane codes, other coded errors", () => {
        const required = fileChooserProblem({ isLoading: false, previews: undefined, error: axiosError(403, { error: "PROFILE_REQUIRED" }), profileMessage })!
        expect(required.message).toBe("Choose a profile first.")
        const lanes = fileChooserProblem({ isLoading: false, previews: undefined, error: axiosError(409, { error: "LANES_FULL: All 3 viewing slots are in use" }), profileMessage })!
        expect(lanes.message).toMatch(/Try again when someone stops watching/)
        expect(fileChooserErrorText(axiosError(500, { error: "SEARCH_RATE_LIMITED" }))).toBe("Too many searches right now. Wait a minute and try again.")
        expect(fileChooserErrorText(axiosError(500, { error: "SOME_NEW_CODE" }))).not.toMatch(/SOME_NEW_CODE/)
    })

    it("keeps a plain server sentence as it is, scrubbed, without an 'Error:' prefix", () => {
        expect(fileChooserErrorText(axiosError(500, { error: "TorBox isn't answering. Try again in a moment.", errorCode: "DEBRID_ERROR" })))
            .toBe("the streaming service isn't answering. Try again in a moment.")
    })
})
