/**
 * Garceslab Anime: the "episode watched" saves of the web player (list
 * progress when playback reaches the credits or 85 %, or "Mark as watched and
 * continue"), sent until the server confirms them. A save that fails is
 * retried with backoff, again when the player leaves the episode, when the
 * tab is hidden or comes back online, and on the next page load, from a queue
 * kept in this browser. One episode of one profile is one entry, and an entry
 * has at most one request in flight, so an episode is saved once.
 *
 * Several tabs share the stored queue: every change re-reads it and writes
 * only its own entry. A save that is sent or cancelled leaves a dated
 * tombstone, so no tab writes it back, and `sync` forgets only what has a
 * tombstone: a save missing from storage for any other reason (two tabs
 * writing at the same moment) is written back by the tab that holds it.
 *
 * An automatic save (playback reached the credits or 85 %) is checked against
 * the list before every send and dropped when the list already has the
 * episode, so a rewatch of an earlier episode never moves the progress back.
 *
 * The same rules as the TV app's queue. Free of React and the browser so it
 * can be unit tested; completion-save.ts wires it to localStorage, the server
 * and the profile session (docs/features/web-episode-watching.md).
 */

/** Where a save goes: the server, and the profile it is for (null without profiles). */
export type CompletionSaveScope = {
    serverUrl: string
    profileId: number | null
}

export type CompletionSaveRequest = CompletionSaveScope & {
    mediaId: number
    malId?: number
    episodeNumber: number
    totalEpisodes: number
    /** The automatic save (not "Mark as watched and continue"): never sent when the list already has the episode. */
    auto?: boolean
}

export type PendingCompletionSave = CompletionSaveRequest & {
    key: string
    /** Epoch ms when it was first requested. */
    createdAt: number
    /** Requests sent so far, over every page load. */
    attempts: number
    lastError?: string
}

export type CompletionSaveOutcome = "saved" | "already-watched" | "dropped" | "cancelled"

export type CompletionSaveError = { status?: number, message: string }

export type CompletionSaveDeps = {
    /** The persisted queue (JSON), or nothing. */
    load: () => string | null | undefined
    persist: (json: string) => void
    /** Sends the progress; throws (with `status` when the server answered) on failure. */
    send: (save: PendingCompletionSave) => Promise<void>
    /** Online, on the same server and with the same profile selected. */
    canSend: (save: PendingCompletionSave) => boolean
    /**
     * Whether the profile's list already has the episode, so the save would
     * only move the progress back: asked before every send of an automatic
     * save, and before the first send of a save from an earlier page load
     * (watched since, maybe on another device).
     */
    alreadyWatched?: (save: PendingCompletionSave) => Promise<boolean>
    now: () => number
    setTimer: (fn: () => void, ms: number) => unknown
    clearTimer: (handle: unknown) => void
    log?: (level: "info" | "warning", message: string) => void
}

/** Waits after the 1st, 2nd, ... failed request of this page load; the last one repeats. */
export const COMPLETION_RETRY_DELAYS_MS = [2_000, 5_000, 15_000, 30_000, 60_000] as const
/** Timed retries in one page load; after that only leaving the episode, reconnecting or the next load try again. */
export const COMPLETION_RETRIES_PER_RUN = 8
/** Requests over every page load before the save is given up. */
export const COMPLETION_MAX_ATTEMPTS = 30
/** A save older than this is given up (the user has moved on). */
export const COMPLETION_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000

export function completionSaveKey(save: CompletionSaveRequest): string {
    return `${save.serverUrl}|${save.profileId ?? "-"}|${save.mediaId}|${save.episodeNumber}`
}

/** The wait before the next timed retry, after `failures` failed requests in this page load. */
export function completionRetryDelayMs(failures: number): number {
    const index = Math.min(Math.max(failures, 1), COMPLETION_RETRY_DELAYS_MS.length) - 1
    return COMPLETION_RETRY_DELAYS_MS[index]
}

/** The server refused the request itself (bad media, unsupported entry): sending it again won't help. */
export function isPermanentCompletionFailure(status: number | undefined): boolean {
    return status === 400 || status === 404 || status === 409 || status === 422
}

function errorOf(error: unknown): CompletionSaveError {
    if (typeof error === "object" && error !== null) {
        const { status, message } = error as { status?: unknown, message?: unknown }
        return { status: typeof status === "number" ? status : undefined, message: typeof message === "string" ? message : String(error) }
    }
    return { message: String(error) }
}

function isEntry(value: unknown): value is PendingCompletionSave {
    if (typeof value !== "object" || value === null) return false
    const v = value as Record<string, unknown>
    return typeof v.serverUrl === "string"
        && (v.profileId === null || typeof v.profileId === "number")
        && typeof v.mediaId === "number" && v.mediaId > 0
        && typeof v.episodeNumber === "number" && v.episodeNumber > 0
        && typeof v.totalEpisodes === "number"
        && typeof v.createdAt === "number"
        && typeof v.attempts === "number"
        && (v.auto === undefined || typeof v.auto === "boolean")
}

/** The stored queue: the saves, and when a save was last sent or cancelled (tombstones, epoch ms). */
export type StoredCompletionQueue = {
    entries: PendingCompletionSave[]
    removed: Record<string, number>
    /** Written in the first format (a plain list, by a tab of an older version): no tombstones known. */
    legacy: boolean
}

export function parseStoredCompletionQueue(json: string | null | undefined): StoredCompletionQueue {
    const empty: StoredCompletionQueue = { entries: [], removed: {}, legacy: false }
    if (!json) return empty
    try {
        const parsed: unknown = JSON.parse(json)
        // The first format: a plain list of saves.
        const list: unknown[] = Array.isArray(parsed) ? parsed : Array.isArray((parsed as { entries?: unknown })?.entries) ? (parsed as { entries: unknown[] }).entries : []
        const removedRaw = !Array.isArray(parsed) && typeof (parsed as { removed?: unknown })?.removed === "object" && (parsed as { removed?: unknown }).removed !== null
            ? (parsed as { removed: Record<string, unknown> }).removed
            : {}
        const removed: Record<string, number> = {}
        for (const [key, at] of Object.entries(removedRaw)) {
            if (typeof at === "number") removed[key] = at
        }
        return { entries: list.filter(isEntry).map(entry => ({ ...entry, key: completionSaveKey(entry) })), removed, legacy: Array.isArray(parsed) }
    }
    catch {
        return empty
    }
}

export function parseCompletionQueue(json: string | null | undefined): PendingCompletionSave[] {
    return parseStoredCompletionQueue(json).entries
}

export type CompletionSaveQueue = {
    /** Queues the save and sends it now if it can be sent. Returns its key. */
    save: (request: CompletionSaveRequest) => string
    /** Drops every queued save (stored by any tab) that matches, like `cancel` (the episode-row eye unmarking). */
    cancelWhere: (match: (save: PendingCompletionSave) => boolean) => Promise<void>
    /** Another tab changed the stored queue: forgets the saves it sent or cancelled. */
    sync: () => void
    /** Sends every queued save that can be sent now (leaving the episode, page load, back online). */
    flush: (reason: string) => Promise<void>
    isPending: (key: string) => boolean
    /**
     * Drops a queued save (the user marked the episode unwatched). Resolves once
     * no request for it is in flight, so a later save of a lower progress
     * reaches the server after it; a request already sent isn't retried.
     */
    cancel: (key: string) => Promise<void>
    pending: () => PendingCompletionSave[]
    subscribe: (listener: (save: PendingCompletionSave, outcome: CompletionSaveOutcome) => void) => () => void
}

export function createCompletionSaveQueue(deps: CompletionSaveDeps): CompletionSaveQueue {
    const log = deps.log ?? (() => {})
    const entries = new Map<string, PendingCompletionSave>()
    /** Entries read from storage: checked with alreadyWatched before the first send of this page load. */
    const restored = new Set<string>()
    const inFlight = new Map<string, Promise<void>>()
    const timers = new Map<string, unknown>()
    const failuresThisRun = new Map<string, number>()
    const listeners = new Set<(save: PendingCompletionSave, outcome: CompletionSaveOutcome) => void>()
    let loaded = false

    /** Re-reads the stored queue (other tabs write it too) and changes only the given entries. */
    function writeStored<T>(change: (stored: Map<string, PendingCompletionSave>, removed: Record<string, number>) => T): T {
        const current = parseStoredCompletionQueue(deps.load())
        const stored = new Map(current.entries.map(entry => [entry.key, entry]))
        const removed = current.removed
        const result = change(stored, removed)
        // Old tombstones go (no save lives that long).
        const now = deps.now()
        for (const [key, at] of Object.entries(removed)) {
            if (now - at > COMPLETION_MAX_AGE_MS) delete removed[key]
        }
        deps.persist(JSON.stringify({ entries: Array.from(stored.values()).map(({ key: _key, ...rest }) => rest), removed }))
        return result
    }

    /** Sent or cancelled (by any tab) after this save was made. */
    function tombstoned(entry: PendingCompletionSave, removed: Record<string, number>) {
        const at = removed[entry.key]
        return at !== undefined && at >= entry.createdAt
    }

    /**
     * Writes the entry; `fresh` (a new save) clears an older tombstone of the same
     * episode. Returns false when another tab sent or cancelled it meanwhile: it
     * isn't written back, and this tab forgets it.
     */
    function storeEntry(entry: PendingCompletionSave, fresh = false): boolean {
        const kept = writeStored((stored, removed) => {
            if (fresh) delete removed[entry.key]
            else if (tombstoned(entry, removed)) return false
            stored.set(entry.key, { ...entry })
            return true
        })
        if (!kept) forgetLocal(entry.key)
        return kept
    }

    function dropStored(...keys: string[]) {
        const now = deps.now()
        writeStored((stored, removed) => {
            for (const key of keys) {
                stored.delete(key)
                removed[key] = now
            }
        })
    }

    /** Forgets a save here only (another tab sent or cancelled it). */
    function forgetLocal(key: string) {
        entries.delete(key)
        clearTimerFor(key)
        restored.delete(key)
        failuresThisRun.delete(key)
    }

    function ensureLoaded() {
        if (loaded) return
        loaded = true
        const now = deps.now()
        const pruned: string[] = []
        for (const entry of parseCompletionQueue(deps.load())) {
            if (now - entry.createdAt > COMPLETION_MAX_AGE_MS || entry.attempts >= COMPLETION_MAX_ATTEMPTS) {
                log("warning", `Gave up the save of episode ${entry.episodeNumber} of ${entry.mediaId} (${entry.attempts} attempts)`)
                pruned.push(entry.key)
                continue
            }
            entries.set(entry.key, entry)
            restored.add(entry.key)
        }
        if (pruned.length) dropStored(...pruned)
    }

    function clearTimerFor(key: string) {
        const handle = timers.get(key)
        if (handle !== undefined) {
            deps.clearTimer(handle)
            timers.delete(key)
        }
    }

    function finish(entry: PendingCompletionSave, outcome: CompletionSaveOutcome) {
        clearTimerFor(entry.key)
        entries.delete(entry.key)
        restored.delete(entry.key)
        failuresThisRun.delete(entry.key)
        dropStored(entry.key)
        notify(entry, outcome)
    }

    function notify(entry: PendingCompletionSave, outcome: CompletionSaveOutcome) {
        for (const listener of Array.from(listeners)) listener(entry, outcome)
    }

    function scheduleRetry(entry: PendingCompletionSave) {
        const failures = failuresThisRun.get(entry.key) ?? 0
        if (failures > COMPLETION_RETRIES_PER_RUN) return
        clearTimerFor(entry.key)
        const handle = deps.setTimer(() => {
            timers.delete(entry.key)
            void attempt(entry.key)
        }, completionRetryDelayMs(failures))
        timers.set(entry.key, handle)
    }

    /** Cancelled while its request was out: nothing more to do or report for it. */
    function cancelled(entry: PendingCompletionSave) {
        return entries.get(entry.key) !== entry
    }

    async function run(entry: PendingCompletionSave) {
        entry.attempts += 1
        if (!storeEntry(entry)) return
        try {
            if ((entry.auto || restored.has(entry.key)) && deps.alreadyWatched && await deps.alreadyWatched(entry)) {
                if (cancelled(entry)) return
                log("info", `Episode ${entry.episodeNumber} of ${entry.mediaId} is already watched, dropped the queued save`)
                finish(entry, "already-watched")
                return
            }
            if (cancelled(entry)) return
            await deps.send(entry)
            if (cancelled(entry)) return
            log("info", `Saved episode ${entry.episodeNumber} of ${entry.mediaId} as watched (attempt ${entry.attempts})`)
            finish(entry, "saved")
        }
        catch (error) {
            if (cancelled(entry)) return
            const { status, message } = errorOf(error)
            if (isPermanentCompletionFailure(status) || entry.attempts >= COMPLETION_MAX_ATTEMPTS) {
                log("warning", `Gave up the save of episode ${entry.episodeNumber} of ${entry.mediaId}: ${message}`)
                finish(entry, "dropped")
                return
            }
            entry.lastError = message
            if (!storeEntry(entry)) return
            failuresThisRun.set(entry.key, (failuresThisRun.get(entry.key) ?? 0) + 1)
            log("warning", `Saving episode ${entry.episodeNumber} of ${entry.mediaId} failed (attempt ${entry.attempts}): ${message}`)
            scheduleRetry(entry)
        }
    }

    async function cancelKey(key: string): Promise<void> {
        const running = inFlight.get(key)
        const entry = entries.get(key)
        if (entry) {
            entries.delete(key)
            clearTimerFor(key)
            restored.delete(key)
            failuresThisRun.delete(key)
            log("info", `Dropped the queued save ${key.split("|").slice(-2).join(" / ")} (marked unwatched)`)
        }
        dropStored(key)
        if (entry) notify(entry, "cancelled")
        if (running) await running
    }

    function attempt(key: string): Promise<void> {
        const running = inFlight.get(key)
        // One request at a time per episode: a second success would be a duplicate.
        if (running) return running
        const entry = entries.get(key)
        if (!entry || !deps.canSend(entry)) return Promise.resolve()
        clearTimerFor(key)
        const promise = run(entry).finally(() => {
            inFlight.delete(key)
        })
        inFlight.set(key, promise)
        return promise
    }

    return {
        save(request) {
            ensureLoaded()
            const key = completionSaveKey(request)
            const existing = entries.get(key)
            if (existing) {
                // Already queued: newer details, still one entry.
                existing.malId = request.malId ?? existing.malId
                existing.totalEpisodes = request.totalEpisodes || existing.totalEpisodes
                // An explicit save of the episode isn't checked against the list any more, and is a
                // new save: another tab's earlier cancel of it doesn't drop it.
                if (!request.auto) existing.auto = false
                if (!storeEntry(existing, !request.auto)) return key
            } else {
                const entry = { ...request, key, createdAt: deps.now(), attempts: 0 }
                entries.set(key, entry)
                storeEntry(entry, true)
            }
            // A save waiting for its backoff keeps waiting; a new one goes now.
            if (!timers.has(key)) void attempt(key)
            return key
        },
        async flush(reason) {
            ensureLoaded()
            if (entries.size === 0) return
            log("info", `Sending ${entries.size} queued episode save(s) (${reason})`)
            await Promise.all(Array.from(entries.keys()).map(key => attempt(key)))
        },
        isPending(key) {
            ensureLoaded()
            return entries.has(key)
        },
        cancel(key) {
            ensureLoaded()
            return cancelKey(key)
        },
        async cancelWhere(match) {
            ensureLoaded()
            const keys = new Set(Array.from(entries.values()).filter(match).map(entry => entry.key))
            // Saves another tab stored (it forgets them on its next sync).
            for (const entry of parseCompletionQueue(deps.load())) {
                if (match(entry)) keys.add(entry.key)
            }
            await Promise.all(Array.from(keys).map(cancelKey))
        },
        sync() {
            ensureLoaded()
            const { entries: storedList, removed, legacy } = parseStoredCompletionQueue(deps.load())
            const stored = new Set(storedList.map(entry => entry.key))
            const lost: PendingCompletionSave[] = []
            for (const entry of Array.from(entries.values())) {
                if (tombstoned(entry, removed)) {
                    // Sent or cancelled by another tab. A request of ours still out finishes, but
                    // isn't stored, retried or reported (`cancelled` in run).
                    forgetLocal(entry.key)
                } else if (!stored.has(entry.key) && !legacy) {
                    // (Written by a tab of an older version: no tombstones to tell a lost save from a
                    // sent one, so nothing is written back on that basis.)
                    // Lost when two tabs wrote at the same moment: this tab still holds it.
                    lost.push(entry)
                }
            }
            for (const entry of lost) storeEntry(entry)
        },
        pending() {
            ensureLoaded()
            return Array.from(entries.values()).map(entry => ({ ...entry }))
        },
        subscribe(listener) {
            listeners.add(listener)
            return () => {
                listeners.delete(listener)
            }
        },
    }
}
