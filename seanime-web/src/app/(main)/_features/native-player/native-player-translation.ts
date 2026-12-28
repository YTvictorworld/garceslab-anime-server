// Garceslab Anime: the server's automatic Spanish translation as a track of the browser's player.
//
// The server tells the player which translation job belongs to the file it plays
// (native-player-subtitle-translation). This session adds the track "Español latino (traducción
// automática)" to the subtitle manager, shows its percentage in the label while it is being made,
// and fills it in as lines arrive: it asks /jobs/:id/lines?since=<seq> when the job's websocket
// events (status, new chunk) say there is something newer, never on a tight timer (a slow status
// check every 20 s covers a missed event while the job runs). For a Spanish-first profile without
// a real Spanish track, it switches to the translated track once it has lines near the position,
// unless the person picked a track themselves.
//
// No React and no browser here: the manager, the requests and the timers are passed in, so it is
// tested with fakes (native-player-translation.test.ts).

import type {
    MKVParser_SubtitleEvent,
    MKVParser_TrackInfo,
    SubTranslate_JobStatus,
    SubTranslate_Line,
    SubTranslate_Lines,
    SubTranslate_Track,
} from "@/api/generated/types"
// Relative, so the unit tests (no path aliases) load them.
import {
    hasTranslatedLinesNear,
    isTranslationRunning,
    linesToSubtitleEvents,
    shouldShowTranslatedTrack,
    TRANSLATED_TRACK_NUMBER,
    translatedTrackInfo,
    translatedTrackIsPreferred,
    translatedTrackLabel,
    type SubTranslateChunkEvent,
} from "../../../../lib/subtranslate/player-track"
import { NO_SUBTITLE_TRACK, pickDefaultSubtitleTrack, type PickableTrack } from "../video-core/video-core-subtitle-pick"

/** What the session needs from the subtitle manager (VideoCoreSubtitleManager). */
export interface TranslatedTrackTarget {
    getTracks(): PickableTrack[]
    getSelectedTrackNumberOrNull(): number | null
    selectTrack(trackNumber: number): Promise<void>
    addEventTrack(track: MKVParser_TrackInfo, options?: { select?: boolean }): Promise<void>
    upsertSubtitleEvents(trackNumber: number, events: MKVParser_SubtitleEvent[]): Promise<void>
    setTrackLabel(trackNumber: number, label: string): void
    /** The person picked a track themselves (menu, keyboard, remote command). */
    hasUserSelection(): boolean
}

/**
 * Whether a failed request will fail the same way again: a 4xx answer (the job was deleted, the
 * profile can't see it…), except a timeout or a rate limit.
 */
export function isPermanentRequestError(err: unknown): boolean {
    const status = (err as { response?: { status?: unknown } } | null)?.response?.status
    return typeof status === "number" && status >= 400 && status < 500 && status !== 408 && status !== 429
}

export type TranslatedTrackDeps = {
    fetchLines: (jobId: string, since: number, gap: "source" | "none") => Promise<SubTranslate_Lines | undefined>
    fetchStatus: (jobId: string) => Promise<SubTranslate_JobStatus | undefined>
    sendPosition: (jobId: string, position: number, paused: boolean) => Promise<unknown>
    /** The player's subtitle language preferences (VideoCoreSettings). */
    preferences: () => { preferredSubtitleLanguage: string, preferredSubtitleBlacklist?: string }
    setTimer: (fn: () => void, ms: number) => unknown
    clearTimer: (handle: unknown) => void
    log?: (message: string, ...args: unknown[]) => void
}

/** A slow status check while the job runs, in case a websocket event was missed. */
export const STATUS_REFRESH_MS = 20_000
/** The first wait after a failed request for lines (doubles up to RETRY_MAX_MS). */
export const RETRY_MIN_MS = 5_000
export const RETRY_MAX_MS = 60_000
/** The most often the position is checked for the automatic switch. */
const AUTO_PICK_CHECK_MS = 1_000

export class TranslatedTrackSession {
    readonly jobId: string
    private status: SubTranslate_JobStatus
    private readonly track: SubTranslate_Track
    private readonly lines = new Map<number, SubTranslate_Line>()
    private seq = 0
    private target: TranslatedTrackTarget | null = null
    // Lines not yet given to the current target (it was attaching, or none was attached).
    private attaching: Promise<void> | null = null

    private fetching = false
    private fetchAgain = false
    private retryMs = RETRY_MIN_MS
    private retryTimer: unknown = null
    private refreshTimer: unknown = null
    private disposed = false
    // The job is gone for this player (a permanent error): no more requests.
    private stopped = false

    // The automatic switch: done (switched, or not to happen), and the last check.
    private autoPickDone = false
    private lastAutoPickCheck = -Infinity

    constructor(status: SubTranslate_JobStatus & { jobId: string, track: SubTranslate_Track }, private readonly deps: TranslatedTrackDeps) {
        this.jobId = status.jobId
        this.status = status
        this.track = status.track
        // The profile's "translate automatically" is off: the track can be chosen, never by itself.
        if (!status.autoTranslate) this.autoPickDone = true
        this.scheduleRefresh()
    }

    /** A session for this state, or null when the file has no translation job to show. */
    static from(status: SubTranslate_JobStatus | null | undefined, deps: TranslatedTrackDeps): TranslatedTrackSession | null {
        if (!shouldShowTranslatedTrack(status)) return null
        return new TranslatedTrackSession(status, deps)
    }

    get label(): string {
        return translatedTrackLabel(this.track.title, this.status.state, this.status.progress)
    }

    get lineCount(): number {
        return this.lines.size
    }

    /** Adds the track to a subtitle manager (a new manager of the same playback gets every line again). */
    attach(target: TranslatedTrackTarget): Promise<void> {
        if (this.disposed) return Promise.resolve()
        if (this.target === target && this.attaching) return this.attaching
        this.target = target
        const run = (async () => {
            await target.addEventTrack(translatedTrackInfo(this.track, this.label), { select: false })
            if (this.target !== target || this.disposed) return
            if (this.lines.size > 0) {
                await target.upsertSubtitleEvents(TRANSLATED_TRACK_NUMBER, linesToSubtitleEvents([...this.lines.values()], this.track.codec))
            }
        })()
        this.attaching = run
        void run.then(() => this.requestLines(), err => this.deps.log?.("Could not add the translated track", err))
        return run
    }

    /** The manager went away (the player closed or made a new one). */
    detach(target: TranslatedTrackTarget) {
        if (this.target === target) {
            this.target = null
            this.attaching = null
        }
    }

    /** A subtitle-translation websocket event (a status; other jobs' events are ignored). */
    onStatus(st: SubTranslate_JobStatus | null | undefined) {
        if (this.disposed || !st || st.jobId !== this.jobId) return
        const before = this.label
        const wasRunning = isTranslationRunning(this.status.state)
        this.status = { ...this.status, ...st, track: this.status.track, autoTranslate: this.status.autoTranslate }
        if (this.label !== before) this.target?.setTrackLabel(TRANSLATED_TRACK_NUMBER, this.label)
        const finished = wasRunning && !isTranslationRunning(st.state)
        if ((st.seq ?? 0) > this.seq || finished) this.requestLines()
        this.scheduleRefresh()
    }

    /** A subtitle-translation-chunk websocket event: newer lines exist. */
    onChunk(chunk: SubTranslateChunkEvent | null | undefined) {
        if (this.disposed || !chunk || chunk.jobId !== this.jobId) return
        if ((chunk.seq ?? 0) > this.seq) this.requestLines()
    }

    /** The player's position moved (timeupdate): maybe the moment to switch to the translation. */
    onTimeUpdate(positionSec: number, nowMs: number) {
        if (this.autoPickDone || nowMs - this.lastAutoPickCheck < AUTO_PICK_CHECK_MS) return
        this.lastAutoPickCheck = nowMs
        void this.maybeAutoPick(positionSec)
    }

    /** A seek, a pause or a resume: the server translates around the new position first. */
    onPosition(positionSec: number, paused: boolean) {
        if (this.disposed) return
        if (isTranslationRunning(this.status.state)) {
            this.deps.sendPosition(this.jobId, positionSec, paused).catch(err => this.deps.log?.("Could not send the position", err))
        }
        this.lastAutoPickCheck = -Infinity
    }

    /** The job can't be read any more (deleted): the lines so far stay, nothing more is asked. */
    private stop() {
        this.stopped = true
        if (this.retryTimer !== null) this.deps.clearTimer(this.retryTimer)
        if (this.refreshTimer !== null) this.deps.clearTimer(this.refreshTimer)
        this.retryTimer = null
        this.refreshTimer = null
    }

    dispose() {
        this.disposed = true
        this.target = null
        this.attaching = null
        if (this.retryTimer !== null) this.deps.clearTimer(this.retryTimer)
        if (this.refreshTimer !== null) this.deps.clearTimer(this.refreshTimer)
        this.retryTimer = null
        this.refreshTimer = null
    }

    //
    // Lines
    //

    /** Asks for the lines newer than the last seq; one request at a time, another after it if asked meanwhile. */
    requestLines() {
        if (this.disposed || this.stopped) return
        if (this.fetching) {
            this.fetchAgain = true
            return
        }
        if (this.retryTimer !== null) {
            this.deps.clearTimer(this.retryTimer)
            this.retryTimer = null
        }
        this.fetching = true
        this.fetchAgain = false
        const since = this.seq
        const gap = this.status.gapFallback === "none" ? "none" : "source"
        this.deps.fetchLines(this.jobId, since, gap)
            .then(async res => {
                if (this.disposed) return
                this.retryMs = RETRY_MIN_MS
                if (res) await this.applyLines(res)
            })
            .catch(err => {
                if (this.disposed) return
                this.deps.log?.("Could not load the translated lines", err)
                if (isPermanentRequestError(err)) {
                    this.stop()
                    return
                }
                this.retryTimer = this.deps.setTimer(() => {
                    this.retryTimer = null
                    this.requestLines()
                }, this.retryMs)
                this.retryMs = Math.min(RETRY_MAX_MS, this.retryMs * 2)
            })
            .finally(() => {
                this.fetching = false
                if (this.fetchAgain && !this.disposed && !this.stopped && this.retryTimer === null) this.requestLines()
            })
    }

    private async applyLines(res: SubTranslate_Lines) {
        const changed: SubTranslate_Line[] = []
        for (const l of res.lines ?? []) {
            if (l.trackNumber && l.trackNumber !== TRANSLATED_TRACK_NUMBER) continue
            this.lines.set(l.readOrder, l)
            changed.push(l)
        }
        if (res.seq > this.seq) this.seq = res.seq
        const target = this.target
        if (target && changed.length > 0) {
            if (this.attaching) await this.attaching
            if (this.target === target && !this.disposed) {
                await target.upsertSubtitleEvents(TRANSLATED_TRACK_NUMBER, linesToSubtitleEvents(changed, this.track.codec))
            }
        }
        this.lastAutoPickCheck = -Infinity
    }

    //
    // Status
    //

    private scheduleRefresh() {
        if (this.refreshTimer !== null) {
            this.deps.clearTimer(this.refreshTimer)
            this.refreshTimer = null
        }
        if (this.disposed || this.stopped || !isTranslationRunning(this.status.state)) return
        this.refreshTimer = this.deps.setTimer(() => {
            this.refreshTimer = null
            this.deps.fetchStatus(this.jobId)
                .then(st => this.onStatus(st))
                .catch(err => {
                    this.deps.log?.("Could not check the translation", err)
                    if (isPermanentRequestError(err)) this.stop()
                    else this.scheduleRefresh()
                })
        }, STATUS_REFRESH_MS)
    }

    //
    // The automatic switch
    //

    private async maybeAutoPick(positionSec: number) {
        const target = this.target
        if (!target || this.autoPickDone) return
        if (target.hasUserSelection()) {
            this.autoPickDone = true // a track picked by hand, even the player's own default
            return
        }
        const prefs = this.deps.preferences()
        const fileTracks = target.getTracks().filter(t => t.number !== TRANSLATED_TRACK_NUMBER)
        if (!translatedTrackIsPreferred(prefs.preferredSubtitleLanguage, prefs.preferredSubtitleBlacklist, fileTracks, this.track.title)) {
            this.autoPickDone = true // English-first profile, or no Spanish wanted: never by itself
            return
        }
        // The player's own start: what it picks without the translation (one track: that one).
        const expected = fileTracks.length === 0 ? NO_SUBTITLE_TRACK
            : fileTracks.length === 1 ? fileTracks[0].number
                : pickDefaultSubtitleTrack(prefs.preferredSubtitleLanguage, prefs.preferredSubtitleBlacklist, fileTracks)
        const current = target.getSelectedTrackNumberOrNull() ?? NO_SUBTITLE_TRACK
        if (current === TRANSLATED_TRACK_NUMBER) {
            this.autoPickDone = true // picked by hand already
            return
        }
        if (current !== expected) {
            // Another track than the player's choice: the person picked it (never overridden). No
            // track yet may still be the player starting up: checked again later.
            if (current !== NO_SUBTITLE_TRACK) this.autoPickDone = true
            return
        }
        if (!hasTranslatedLinesNear(this.lines.values(), positionSec)) return
        this.autoPickDone = true
        this.deps.log?.("Switching to the translated subtitles")
        await target.selectTrack(TRANSLATED_TRACK_NUMBER)
    }
}
