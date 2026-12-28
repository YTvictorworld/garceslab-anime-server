import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { logger } from "@/lib/helpers/debug"
import { createReconnectTracker } from "@/lib/server/reconnect-resync"
import { useQueryClient } from "@tanstack/react-query"
import React from "react"

/**
 * Garceslab Anime: refreshed when the live connection comes back (like the TV's
 * use-resync-on-reconnect.ts): the server status, the lists and their progress, the library and
 * Continue watching, the watch history, the open anime page and its episodes, the schedule and the
 * upcoming and missing episodes. Events sent while the connection was down (a finished episode on
 * another device, a list change) are lost, so these would stay stale until the page is reloaded.
 * Torrent searches and file lists are left alone: they are slow, and the viewer asks for them.
 */
export const RESYNC_QUERY_KEYS: readonly string[] = [
    API_ENDPOINTS.STATUS.GetStatus.key,
    API_ENDPOINTS.ANILIST.GetAnimeCollection.key,
    API_ENDPOINTS.ANILIST.GetRawAnimeCollection.key,
    API_ENDPOINTS.ANIME_COLLECTION.GetLibraryCollection.key,
    API_ENDPOINTS.ANIME_COLLECTION.GetAnimeCollectionSchedule.key,
    API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.key,
    API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.key,
    API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgress.key,
    API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgressBatch.key,
    API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.key,
    API_ENDPOINTS.ANIME.GetAnimeEpisodeCollection.key,
    API_ENDPOINTS.ANIME_ENTRIES.GetUpcomingEpisodes.key,
    API_ENDPOINTS.ANIME_ENTRIES.GetMissingEpisodes.key,
]

/**
 * After the server connection drops and comes back (not on the first connection), reads again
 * what the lost events would have changed, at most once per RESYNC_MIN_GAP_MS (reconnect-resync.ts).
 */
export function useResyncOnReconnect(connected: boolean) {
    const queryClient = useQueryClient()
    const [tracker] = React.useState(() => createReconnectTracker())
    /** The timer of the re-sync held back by the minimum gap (a trailing throttle). */
    const trailingTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null)

    const resync = React.useCallback((reason: string) => {
        logger("WebsocketResync").info(reason)
        // Only the queries on screen refetch now; the others are marked stale for their next use.
        for (const queryKey of RESYNC_QUERY_KEYS) {
            void queryClient.invalidateQueries({ queryKey: [queryKey] }, { cancelRefetch: false })
        }
    }, [queryClient])

    React.useEffect(() => () => {
        if (trailingTimer.current) clearTimeout(trailingTimer.current)
    }, [])

    React.useEffect(() => {
        if (tracker.update(connected)) {
            resync("Live connection is back; refreshing what may have changed meanwhile")
            return
        }
        const dueAt = tracker.trailingResyncAt()
        if (dueAt === null || trailingTimer.current) return
        trailingTimer.current = setTimeout(() => {
            trailingTimer.current = null
            if (tracker.takeTrailingResync()) resync("Live connection came back again within the gap; refreshing once more")
        }, Math.max(0, dueAt - Date.now()))
    }, [connected, resync, tracker])
}
