import { buildSeaQuery } from "@/api/client/requests"
import { getServerBaseUrl } from "@/api/client/server-url"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { Anime_Entry } from "@/api/generated/types"
import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { logger } from "@/lib/helpers/debug"
import { getActiveProfileSession } from "@/lib/server/profile-session"
import { useQueryClient } from "@tanstack/react-query"
import axios from "axios"
import { useAtomValue } from "jotai"
import React from "react"
import { progressAfterMarkUnwatched, unmarkResendNeeded } from "./mark-watched"
import { createCompletionSaveQueue, type CompletionSaveQueue, type CompletionSaveRequest, type PendingCompletionSave } from "./completion-save-queue"

/**
 * Garceslab Anime: the web player's "episode watched" saves, wired to this
 * browser (docs/features/web-episode-watching.md). The queue is kept in
 * localStorage, sent as the profile that watched (never as another one), and
 * flushed on page load, when the tab is hidden, when the browser is back
 * online and when the player leaves the episode.
 */

const STORAGE_KEY = "garceslab-completion-saves"
const log = logger("EPISODE WATCHED")

let password: string | undefined
let queue: CompletionSaveQueue | null = null

function storage(): Storage | null {
    try {
        return typeof window !== "undefined" ? window.localStorage : null
    }
    catch {
        return null
    }
}

/** The server and profile a save made now is for. */
export function currentCompletionScope(): { serverUrl: string, profileId: number | null } {
    return { serverUrl: getServerBaseUrl(), profileId: getActiveProfileSession()?.profileId ?? null }
}

function isOnline() {
    return typeof navigator === "undefined" || navigator.onLine !== false
}

function asSaveError(error: unknown): { status?: number, message: string } {
    if (axios.isAxiosError(error)) {
        const data = error.response?.data as { error?: unknown } | undefined
        return { status: error.response?.status, message: typeof data?.error === "string" ? data.error : error.message }
    }
    return { message: error instanceof Error ? error.message : String(error) }
}

async function sendSave(save: PendingCompletionSave) {
    try {
        await buildSeaQuery<boolean>({
            endpoint: API_ENDPOINTS.ANIME_ENTRIES.UpdateAnimeEntryProgress.endpoint,
            method: "POST",
            data: { mediaId: save.mediaId, malId: save.malId, episodeNumber: save.episodeNumber, totalEpisodes: save.totalEpisodes },
            password,
        })
    }
    catch (error) {
        throw asSaveError(error)
    }
}

async function alreadyWatched(save: PendingCompletionSave): Promise<boolean> {
    try {
        const entry = await buildSeaQuery<Anime_Entry>({
            endpoint: API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.endpoint.replace("{id}", String(save.mediaId)),
            method: "GET",
            password,
        })
        return (entry?.listData?.progress ?? 0) >= save.episodeNumber
    }
    catch (error) {
        // An automatic save must not be sent blind (it could move the progress back): the queue
        // retries it with its backoff. A save from an earlier page load that the user asked for is
        // sent anyway (the same progress again changes nothing).
        if (save.auto) throw asSaveError(error)
        return false
    }
}

/** The page's queue (one per tab). */
export function getCompletionSaveQueue(): CompletionSaveQueue {
    if (queue) return queue
    queue = createCompletionSaveQueue({
        load: () => storage()?.getItem(STORAGE_KEY),
        persist: json => {
            try {
                storage()?.setItem(STORAGE_KEY, json)
            }
            catch {
                // Storage full or blocked: the queue still works for this page load.
            }
        },
        send: sendSave,
        canSend: save => {
            const scope = currentCompletionScope()
            return isOnline() && save.serverUrl === scope.serverUrl && save.profileId === scope.profileId
        },
        alreadyWatched,
        now: () => Date.now(),
        setTimer: (fn, ms) => setTimeout(fn, ms),
        clearTimer: handle => clearTimeout(handle as ReturnType<typeof setTimeout>),
        log: (level, message) => (level === "warning" ? log.warning(message) : log.info(message)),
    })
    return queue
}

/** Queues the "watched" save of an episode for the current profile (`auto`: the automatic one); returns its key. */
export function saveEpisodeCompletion(request: Omit<CompletionSaveRequest, "serverUrl" | "profileId">): string {
    return getCompletionSaveQueue().save({ ...currentCompletionScope(), ...request })
}

/**
 * Drops the queued "watched" saves of an anime's episodes after `progress`
 * (for the current profile), and waits for a request of theirs already sent:
 * marking an episode unwatched goes to the server after them, so they can't
 * mark it watched again.
 */
export function cancelQueuedSavesAfter(mediaId: number, progress: number): Promise<void> {
    const scope = currentCompletionScope()
    return getCompletionSaveQueue().cancelWhere(save => save.serverUrl === scope.serverUrl
        && save.profileId === scope.profileId
        && save.mediaId === mediaId
        && save.episodeNumber > progress)
}

/**
 * The delayed resend of an unmark (the server may still have been saving the
 * completion it heard): a plain progress write of N - 1 that leaves the other
 * queued saves alone, sent only when the list shows episode N watched again.
 * Resolves whether it was sent.
 */
export async function resendUnmark(mediaId: number, episodeNumber: number, totalEpisodes: number): Promise<boolean> {
    try {
        const entry = await buildSeaQuery<Anime_Entry>({
            endpoint: API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.endpoint.replace("{id}", String(mediaId)),
            method: "GET",
            password,
        })
        if (!unmarkResendNeeded(entry?.listData?.progress, episodeNumber)) return false
        await buildSeaQuery<boolean>({
            endpoint: API_ENDPOINTS.ANIME_ENTRIES.UpdateAnimeEntryProgress.endpoint,
            method: "POST",
            data: { mediaId, episodeNumber: progressAfterMarkUnwatched(episodeNumber), totalEpisodes },
            password,
        })
        log.info(`Sent the unmark of episode ${episodeNumber} of ${mediaId} again (the completion had landed after it)`)
        return true
    }
    catch {
        // Can't tell or can't send: leave the list as it is.
        return false
    }
}

export function flushCompletionSaves(reason: string) {
    void getCompletionSaveQueue().flush(reason)
}

/**
 * Mounted once per profile: sends what an earlier page load left, again when
 * the browser is back online or the tab is hidden, and refreshes the anime's
 * list entry once a save is confirmed.
 */
export function CompletionSavesSync() {
    const token = useAtomValue(serverAuthTokenAtom)
    const qc = useQueryClient()
    password = token

    React.useEffect(() => {
        const q = getCompletionSaveQueue()
        void q.flush("page load")
        const unsubscribe = q.subscribe((save, outcome) => {
            if (outcome === "dropped" || outcome === "cancelled") return
            void qc.invalidateQueries({ queryKey: [API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.key, String(save.mediaId)] })
            void qc.invalidateQueries({ queryKey: [API_ENDPOINTS.ANILIST.GetAnimeCollection.key] })
            void qc.invalidateQueries({ queryKey: [API_ENDPOINTS.ANIME_COLLECTION.GetLibraryCollection.key] })
        })
        const onOnline = () => void q.flush("back online")
        // Another tab sent or cancelled a save: forget it here too.
        const onStorage = (e: StorageEvent) => {
            if (e.key === STORAGE_KEY || e.key === null) q.sync()
        }
        window.addEventListener("storage", onStorage)
        const onHidden = () => {
            if (document.visibilityState === "hidden") void q.flush("tab hidden")
        }
        window.addEventListener("online", onOnline)
        document.addEventListener("visibilitychange", onHidden)
        return () => {
            unsubscribe()
            window.removeEventListener("online", onOnline)
            window.removeEventListener("storage", onStorage)
            document.removeEventListener("visibilitychange", onHidden)
        }
    }, [qc])

    return null
}
