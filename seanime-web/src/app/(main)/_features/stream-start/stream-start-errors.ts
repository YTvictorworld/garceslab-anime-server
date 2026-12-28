import { scrubSensitiveText } from "../../../../lib/server/server-error-messages"

/**
 * Garceslab Anime: the server's structured errors as the web gets them (an Axios error whose
 * response body has "error", "errorCode", "retryable" and "details"; server #14, #151). The same
 * reading as the TV app's src/shared/utils/server-errors.ts, so both clients act on the same codes.
 *
 * Pure (no React), so vitest can load it.
 */

type ErrorBody = { error?: unknown; message?: unknown; errorCode?: unknown; retryable?: unknown; details?: unknown }

/** The error answer's body: an Axios error's response data, a body object, or a bare text. */
function errorBody(error: unknown): ErrorBody | string | null {
    if (typeof error === "string") return error
    if (typeof error !== "object" || error === null) return null
    const response = (error as { response?: { data?: unknown } }).response
    if (response && typeof response === "object" && "data" in response) {
        const data = response.data
        if (typeof data === "string") return data
        if (typeof data === "object" && data !== null) return data as ErrorBody
    }
    return error as ErrorBody
}

function errorText(error: unknown): string {
    const body = errorBody(error)
    if (typeof body === "string") return body
    if (!body) return ""
    if (typeof body.error === "string") return body.error
    if (typeof body.message === "string") return body.message
    return ""
}

/**
 * The machine code of an error: its "errorCode" field, else the code its text starts with
 * ("STREAM_START_SUPERSEDED: ..." gives "STREAM_START_SUPERSEDED"), else "".
 */
export function serverErrorCode(error: unknown): string {
    const body = errorBody(error)
    if (body && typeof body === "object" && typeof body.errorCode === "string" && body.errorCode !== "") return body.errorCode
    const match = /^([A-Z][A-Z0-9_]+)(?::|$)/.exec(errorText(error).trim())
    return match ? match[1] : ""
}

/** Whether another try can work: false only when the server said retryable: false. */
export function canRetryServerError(error: unknown): boolean {
    const body = errorBody(error)
    return !(body && typeof body === "object" && body.retryable === false)
}

/** The error's details object, or {}. */
export function serverErrorDetails(error: unknown): Record<string, unknown> {
    const body = errorBody(error)
    if (!body || typeof body !== "object") return {}
    const details = body.details
    return typeof details === "object" && details !== null && !Array.isArray(details) ? details as Record<string, unknown> : {}
}

/**
 * The server's text for an error, safe to show: without a leading code, links, tokens or a debrid
 * service's name (scrubSensitiveText), or the fallback when there is no text.
 */
export function serverErrorText(error: unknown, fallback: string): string {
    const text = scrubSensitiveText(errorText(error).trim().replace(/^[A-Z][A-Z0-9_]+:\s*/, ""))
    return text || fallback
}

/** The raw text of an error (for matching only, never shown as is). */
export function rawServerErrorText(error: unknown): string {
    return errorText(error)
}
