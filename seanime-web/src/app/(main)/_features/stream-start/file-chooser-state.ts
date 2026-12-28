import { plainServerErrorMessage, scrubSensitiveText } from "../../../../lib/server/server-error-messages"
import { canRetryServerError, rawServerErrorText, serverErrorCode, serverErrorDetails, serverErrorText } from "./stream-start-errors"

/**
 * Garceslab Anime: what the file chooser (the debrid and torrent streaming "select a file" drawer)
 * shows when it has no files to list. The server answers why with a machine code
 * (docs/features/file-chooser-errors.md); this is the TV app's file-chooser-state.ts for the web.
 *
 * - `empty`: the server answered `[]`: the release holds no video file.
 * - `pending`: the file list couldn't be read in time (FILE_LIST_PENDING). The release isn't
 *   ready, but when `canStartWithoutFile` is true it can still play: the server picks the
 *   episode's file once the files are known ("Play anyway", or auto-select).
 * - `error`: any other failure, with the server's text; Retry only when `retryable`.
 */
export type FileChooserProblem =
    | { kind: "empty"; message: string }
    | { kind: "pending"; message: string; canStartWithoutFile: boolean; retryable: boolean }
    | { kind: "error"; message: string; retryable: boolean }

export const NO_VIDEO_FILES_MESSAGE = "No video files found in this release yet."
export const FILE_LIST_PENDING_FALLBACK = "This release's file list isn't ready yet."
export const FILE_LIST_ERROR_FALLBACK = "The server couldn't list this release's files."

/**
 * The text of a failure that isn't FILE_LIST_PENDING, worded as the web's error toasts word it
 * (serverErrorToastText): the profile and playback lane codes (PROFILE_REQUIRED, LANES_FULL,
 * PLAYBACK_BUSY...) through `profileMessage` (requests.ts' getProfileErrorMessage), the other
 * coded errors and access refusals in plain words, else the server's text; always scrubbed, never a
 * raw code. Without the toast's "Error: " prefix, since it shows inside the chooser.
 */
export function fileChooserErrorText(error: unknown, profileMessage?: (err: string) => string): string {
    const raw = rawServerErrorText(error).trim()
    if (raw) {
        const profile = profileMessage?.(raw)
        if (profile) return scrubSensitiveText(profile)
        const plain = plainServerErrorMessage(raw)
        if (plain) return scrubSensitiveText(plain)
    }
    return serverErrorText(error, FILE_LIST_ERROR_FALLBACK)
}

/** Null while loading, or when there are files to show. */
export function fileChooserProblem(input: {
    isLoading: boolean
    previews: readonly unknown[] | null | undefined
    error: unknown
    /** requests.ts' getProfileErrorMessage (kept out of here so this file stays free of React). */
    profileMessage?: (err: string) => string
}): FileChooserProblem | null {
    if (input.isLoading) return null
    if (input.error) {
        const retryable = canRetryServerError(input.error)
        if (serverErrorCode(input.error) === "FILE_LIST_PENDING") {
            return {
                kind: "pending",
                message: serverErrorText(input.error, FILE_LIST_PENDING_FALLBACK),
                canStartWithoutFile: serverErrorDetails(input.error).canStartWithoutFile === true,
                retryable,
            }
        }
        return { kind: "error", message: fileChooserErrorText(input.error, input.profileMessage), retryable }
    }
    if (Array.isArray(input.previews) && input.previews.length > 0) return null
    return { kind: "empty", message: NO_VIDEO_FILES_MESSAGE }
}

/** The title above the message. */
export function fileChooserProblemTitle(problem: FileChooserProblem): string {
    switch (problem.kind) {
        case "pending":
            return "This release isn't ready yet"
        case "empty":
            return "No video files"
        default:
            return "Couldn't list the files"
    }
}

/**
 * The Retry button: hidden when the server says another try can't work (or there is nothing to
 * retry), busy while the list is being asked for again.
 */
export type FileChooserRetry = "hidden" | "ready" | "retrying"

export function fileChooserRetry(problem: FileChooserProblem, refetching: boolean): FileChooserRetry {
    if (problem.kind === "empty" || !problem.retryable) return "hidden"
    return refetching ? "retrying" : "ready"
}

/** "Play anyway" (a start without a file: the server picks the episode's file later). */
export function canPlayAnyway(problem: FileChooserProblem): boolean {
    return problem.kind === "pending" && problem.canStartWithoutFile
}
