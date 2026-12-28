// Garceslab Anime (#372): plain words for the server's coded errors and access refusals, so a
// toast never shows a raw "CODE: …" or an access-check message. The profile and playback lane
// codes (PLAYBACK_BUSY, LANES_FULL, PROFILE_*) have their own messages in api/client/requests.ts.

/** The server's access checks refuse with these texts (security module, local_security.go). */
const accessRefusals: Array<[RegExp, string]> = [
    [/requires either a server password or a trusted local origin/i,
        "This server only answers devices at home or on your tailnet. To use it from anywhere else, set a server password first."],
    [/requires a trusted local origin when secure mode is strict/i,
        "With strict security, this can only be done on the server's own machine."],
    [/disabled when secure mode is strict/i,
        "This is turned off while the server uses strict security."],
]

const codeMessages: Record<string, string> = {
    STREAM_START_SUPERSEDED: "You started another episode on this device, so this one was stopped.",
    STREAM_START_SESSION_ENDED: "This device stopped watching before the episode was ready. Try again.",
    VIEWER_NO_CLIENT_ID: "This device isn't connected to the server yet. Reload the page and try again.",
    VIEWER_SESSION_NOT_FOUND: "That device isn't watching anymore.",
    PLAYBACK_ACTIVE: "Something is playing right now. Try again when it ends.",
    TV_UPDATER_NOT_CONFIGURED: "TV updates aren't set up on this server.",
    TV_UPDATER_UNREACHABLE: "The TV update service isn't answering. Try again later.",
    TV_UPDATER_INVALID_SETTINGS: "That TV update address isn't valid.",
    TV_UPDATER_SET_BY_ENV: "This setting is fixed on the server and can't be changed here.",
    SEARCH_RATE_LIMITED: "Too many searches right now. Wait a minute and try again.",
    UNAUTHENTICATED: "Enter the server password to continue.",
    // Playback sessions (#100, plan §8.5). The server sends these with their own text; this is
    // for a bare code.
    TRANSCODE_BUSY: "The server is already converting as many videos as it can. Try again in a few minutes, or pick another release.",
    SERVER_TOO_HOT: "The server is too hot to convert video right now. Try again in a few minutes, or pick another release.",
    CONVERSION_UNAVAILABLE: "This server can't convert video right now, and this release can't play on this device. Pick another release.",
    SOURCE_EXPIRED: "The link to this episode expired. Press play again.",
    SOURCE_UNREADABLE: "The server couldn't read this episode's file. Try another release.",
    SESSION_ENDED: "This playback ended. Press play again.",
    PLAYBACK_CHANGED: "This playback just changed. Trying again.",
    SEGMENT_FAILED: "The server couldn't prepare this part of the episode. Try again.",
}

// Names of the debrid services the server can use: never shown to the person.
const providerNames = /\b(torbox|real[\s-]?debrid|all[\s-]?debrid|premiumize(?:\.me)?|debrid[\s-]?link|offcloud)\b/gi

/**
 * A server text made safe to show: no web addresses (a debrid download link carries the
 * account's token), no token or key parameters, no debrid service names.
 */
export function scrubSensitiveText(text: string | null | undefined): string {
    if (!text) return ""
    return text
        .replace(/\b[a-z][a-z0-9+.-]*:\/\/\S+/gi, "[link]")
        .replace(/\{\{SERVER_URL\}\}\S*/g, "[link]")
        .replace(/\b(token|access_token|apikey|api_key|key|password|secret)=[^\s&"']+/gi, "$1=[hidden]")
        .replace(providerNames, "the streaming service")
        .trim()
}

// A code at the start of an error: "CODE" or "CODE: detail".
const codePrefix = /^([A-Z][A-Z0-9_]{3,})(?::\s*(.*))?$/s

/**
 * The plain message for a server error text, or null when it has no code and isn't an access
 * refusal (the caller shows it as before). Never returns the raw code.
 */
export function plainServerErrorMessage(err: string | null | undefined): string | null {
    const text = (err ?? "").trim()
    if (!text) return null
    for (const [pattern, message] of accessRefusals) {
        if (pattern.test(text)) return message
    }
    const m = text.match(codePrefix)
    if (!m) return null
    const known = codeMessages[m[1]]
    if (known) return known
    // An unknown code: its detail when there is one, else a neutral sentence.
    const detail = scrubSensitiveText(m[2] ?? "")
    if (detail) return detail.charAt(0).toUpperCase() + detail.slice(1)
    return "The server couldn't do this right now. Try again."
}

/**
 * The text of a request's error toast (api/client/requests.ts): the profile and lane codes
 * (profileMessage), the coded errors and access refusals in plain words, AniList's errors, else
 * the server's text. Every text goes through scrubSensitiveText.
 */
export function serverErrorToastText(data: unknown, profileMessage: (err: string) => string): string {
    if (typeof data === "string") return "Server Error: " + scrubSensitiveText(data)

    const err = (data as { error?: unknown } | null)?.error
    if (typeof err !== "string" || !err) return "Unknown error"

    const profile = profileMessage(err)
    if (profile) return profile

    const plain = plainServerErrorMessage(err)
    if (plain) return scrubSensitiveText(plain)

    if (err.includes("Too many requests"))
        return "AniList: Too many requests, please wait a moment and try again."

    try {
        const graphqlErr = JSON.parse(err) as any
        console.log("AniList error", graphqlErr)
        if (graphqlErr.graphqlErrors && graphqlErr.graphqlErrors.length > 0 && !!graphqlErr.graphqlErrors[0]?.message) {
            return "AniList error: " + scrubSensitiveText(String(graphqlErr.graphqlErrors[0]?.message))
        }
        return "AniList error"
    }
    catch (e) {
        if (err.includes("no cached data") || err.includes("cache lookup failed")) {
            return ""
        }
        return "Error: " + scrubSensitiveText(err)
    }
}
