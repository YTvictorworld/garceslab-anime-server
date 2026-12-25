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
    const detail = (m[2] ?? "").trim()
    if (detail) return detail.charAt(0).toUpperCase() + detail.slice(1)
    return "The server couldn't do this right now. Try again."
}
