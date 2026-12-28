import { scrubSensitiveText } from "../../../../lib/server/server-error-messages"

/**
 * Garceslab Anime: the step names the web shows while an episode starts (the floating stream pill,
 * the player's loading screen): plain, generic words instead of the server's technical texts
 * ("Analyzing selected torrent...", "Awaiting stream: 45%", "Adding torrent \"[Group] Show...\""),
 * and never the debrid service's name. The same steps as the TV app (stream-start-steps.ts there).
 * A text that isn't a known step (the language wait, say) is shown as the server wrote it, scrubbed
 * (no service name, link or token).
 *
 * Pure (no React), so vitest can load it (stream-start-steps.test.ts).
 */

export type StreamStartStep = "searching" | "adding" | "downloading" | "preparing" | "starting"

export const STREAM_START_STEP_LABELS: Record<StreamStartStep, string> = {
    searching: "Searching for a release...",
    adding: "Adding the release...",
    downloading: "Downloading...",
    preparing: "Preparing...",
    starting: "Starting playback...",
}

/** The step a server text describes, or null for a text that isn't a known step. */
export function streamStartStep(message: string | null | undefined, status?: string | null): StreamStartStep | null {
    const text = (message ?? "").toLowerCase()
    // Texts that already say more than a step name keep their own words: the language wait
    // ("Downloading the Spanish release… 40%", "Spanish release not ready, starting another
    // release…") and "Waiting for the release's files…".
    if (/not ready|waiting for|downloading the .+ release/.test(text)) return null
    if (/link sent|stream started|ready to stream|sending stream|starting playback/.test(text)) return "starting"
    if (/prepar|selecting file|choosing file|stream file/.test(text)) return "preparing"
    if (/analy[sz]|adding/.test(text)) return "adding"
    if (/select|search|finding|looking for/.test(text)) return "searching"
    if (/download|awaiting stream|\d+(?:\.\d+)?\s*%/.test(text)) return "downloading"
    if (/check|loading|metadata/.test(text)) return "preparing"
    if (status === "ready") return "starting"
    if (status === "started" || status === "downloading") return text ? null : "preparing"
    return null
}

function percentIn(message: string): number | null {
    const match = /(\d{1,3}(?:\.\d+)?)\s*%/.exec(message)
    if (!match) return null
    const value = Math.round(Number(match[1]))
    return value >= 0 && value <= 100 ? value : null
}

/** The text to show for a server step message (debrid stream state, the player's loading step). */
export function streamStartStepLabel(message: string | null | undefined, status?: string | null): string {
    const text = (message ?? "").trim()
    const step = streamStartStep(text, status)
    if (!step) return text ? scrubSensitiveText(text) : STREAM_START_STEP_LABELS.preparing
    if (step === "downloading") {
        const percent = percentIn(text)
        return percent === null ? STREAM_START_STEP_LABELS.downloading : `Downloading... ${percent}%`
    }
    return STREAM_START_STEP_LABELS[step]
}

/**
 * The torrent streaming start's states (the "torrentstream-state" loading event). The release's
 * name isn't repeated in the step: it shows above it.
 */
export function torrentStreamLoadingStepLabel(state: string | null | undefined): string {
    switch (state) {
        case null:
        case undefined:
        case "":
            return ""
        case "SEARCHING_TORRENTS":
            return STREAM_START_STEP_LABELS.searching
        case "ADDING_TORRENT":
            return STREAM_START_STEP_LABELS.adding
        case "LOADING":
        case "CHECKING_TORRENT":
        case "SELECTING_FILE":
            return STREAM_START_STEP_LABELS.preparing
        case "SENDING_STREAM_TO_MEDIA_PLAYER":
            return STREAM_START_STEP_LABELS.starting
        default:
            return streamStartStepLabel(state)
    }
}

/**
 * Auto-select's steps (the "stream-auto-select-status" event): its texts name the search
 * extension and the episode ("Querying nyaa for Episode 3 [1080p]..."); the web shows the step.
 * Null once auto-select is done ("completed"), so the start's own step (adding, downloading)
 * shows instead of "Best file selected!".
 */
export function autoSelectStepLabel(step: string | null | undefined, detail?: string | null): string | null {
    switch (step) {
        case "completed":
            return null
        case "searching":
        case "ranking":
        case "analyzing":
            return STREAM_START_STEP_LABELS.searching
        case "probing":
            return STREAM_START_STEP_LABELS.preparing
        default:
            return detail ? streamStartStepLabel(detail) : STREAM_START_STEP_LABELS.searching
    }
}
