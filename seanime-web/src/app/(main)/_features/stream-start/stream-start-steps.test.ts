import { describe, expect, it } from "vitest"
import { autoSelectStepLabel, STREAM_START_STEP_LABELS, streamStartStepLabel, torrentStreamLoadingStepLabel } from "./stream-start-steps"

describe("streamStartStepLabel", () => {
    it("reads the server's debrid steps as plain step names", () => {
        expect(streamStartStepLabel("Selecting best torrent...", "downloading")).toBe(STREAM_START_STEP_LABELS.searching)
        expect(streamStartStepLabel("Analyzing selected torrent...", "downloading")).toBe(STREAM_START_STEP_LABELS.adding)
        expect(streamStartStepLabel("Adding torrent...", "downloading")).toBe(STREAM_START_STEP_LABELS.adding)
        expect(streamStartStepLabel("Downloading torrent...", "downloading")).toBe("Downloading...")
        expect(streamStartStepLabel("Downloading torrent: 45%", "downloading")).toBe("Downloading... 45%")
        expect(streamStartStepLabel("Downloading… 37%", "downloading")).toBe("Downloading... 37%")
        expect(streamStartStepLabel("Awaiting stream: 80%")).toBe("Downloading... 80%")
        expect(streamStartStepLabel("Checking stream file...", "downloading")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(streamStartStepLabel("Ready to stream the file", "ready")).toBe(STREAM_START_STEP_LABELS.starting)
        expect(streamStartStepLabel("External player link sent", "ready")).toBe(STREAM_START_STEP_LABELS.starting)
        expect(streamStartStepLabel("", "ready")).toBe(STREAM_START_STEP_LABELS.starting)
        expect(streamStartStepLabel("Stream started", "started")).toBe(STREAM_START_STEP_LABELS.starting)
    })

    it("reads the player's loading steps the same way", () => {
        expect(streamStartStepLabel("Loading stream...")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(streamStartStepLabel("Loading metadata...")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(streamStartStepLabel(null)).toBe(STREAM_START_STEP_LABELS.preparing)
    })

    it("keeps texts that say more, and never names the debrid service", () => {
        expect(streamStartStepLabel("Downloading the Spanish release… 40%", "downloading")).toBe("Downloading the Spanish release… 40%")
        expect(streamStartStepLabel("Spanish release not ready, starting another release…")).toBe("Spanish release not ready, starting another release…")
        expect(streamStartStepLabel("Waiting for the release's files…")).toBe("Waiting for the release's files…")
        expect(streamStartStepLabel("Downloading in TorBox… 12%")).toBe("Downloading... 12%")
        expect(streamStartStepLabel("Waiting for TorBox to cache the release")).toBe("Waiting for the streaming service to cache the release")
        for (const message of ["TorBox: queued", "Real-Debrid is slow", "Torbox busy", "Premiumize waiting for files", "AllDebrid not ready"]) {
            expect(streamStartStepLabel(message), message).not.toMatch(/torbox|real-?debrid|premiumize|all-?debrid/i)
        }
    })

    it("never shows a link or a token", () => {
        const label = streamStartStepLabel("Waiting for https://example.invalid/d?token=abc123")
        expect(label).not.toMatch(/https?:|abc123/)
    })
})

describe("torrentStreamLoadingStepLabel", () => {
    it("maps the torrent streaming states to the same steps, without the release name", () => {
        expect(torrentStreamLoadingStepLabel(null)).toBe("")
        expect(torrentStreamLoadingStepLabel("SEARCHING_TORRENTS")).toBe(STREAM_START_STEP_LABELS.searching)
        expect(torrentStreamLoadingStepLabel("ADDING_TORRENT")).toBe(STREAM_START_STEP_LABELS.adding)
        expect(torrentStreamLoadingStepLabel("CHECKING_TORRENT")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(torrentStreamLoadingStepLabel("SELECTING_FILE")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(torrentStreamLoadingStepLabel("LOADING")).toBe(STREAM_START_STEP_LABELS.preparing)
        expect(torrentStreamLoadingStepLabel("SENDING_STREAM_TO_MEDIA_PLAYER")).toBe(STREAM_START_STEP_LABELS.starting)
    })
})

describe("autoSelectStepLabel", () => {
    it("shows the search step instead of the extension and episode details", () => {
        expect(autoSelectStepLabel("searching", "Querying nyaa for Episode 3 [1080p]...")).toBe(STREAM_START_STEP_LABELS.searching)
        expect(autoSelectStepLabel("ranking", "Filtering and sorting candidates...")).toBe(STREAM_START_STEP_LABELS.searching)
        expect(autoSelectStepLabel("analyzing", "Selecting best file from top candidates...")).toBe(STREAM_START_STEP_LABELS.searching)
        expect(autoSelectStepLabel("probing", "Checking audio languages… (1/3)")).toBe(STREAM_START_STEP_LABELS.preparing)
    })

    it("steps aside once auto-select is done, so the start's own step shows", () => {
        expect(autoSelectStepLabel("completed", "Best file selected!")).toBeNull()
    })
})
