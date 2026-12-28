import { useServerMutation, useServerQuery } from "@/api/client/requests"
import { GetContinuityWatchHistoryItem_Variables, UpdateContinuityWatchHistoryItem_Variables } from "@/api/generated/endpoint.types"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import {
    Continuity_EpisodeProgress,
    Continuity_EpisodeProgressByMedia,
    Continuity_WatchHistory,
    Continuity_WatchHistoryItemResponse,
    Nullish,
} from "@/api/generated/types"
import { type EpisodePositions, episodePositionsWaitMs, getEpisodeResumePosition, getSavedEpisodeMinutesLeft, getSavedEpisodePercent } from "@/app/(main)/_features/episode-watch/resume-position"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { logger } from "@/lib/helpers/debug"
import { useQueryClient } from "@tanstack/react-query"
import React from "react"

export function useUpdateContinuityWatchHistoryItem() {
    const qc = useQueryClient()
    return useServerMutation<boolean, UpdateContinuityWatchHistoryItem_Variables>({
        endpoint: API_ENDPOINTS.CONTINUITY.UpdateContinuityWatchHistoryItem.endpoint,
        method: API_ENDPOINTS.CONTINUITY.UpdateContinuityWatchHistoryItem.methods[0],
        mutationKey: [API_ENDPOINTS.CONTINUITY.UpdateContinuityWatchHistoryItem.key],
        onSuccess: async () => {
            await qc.invalidateQueries({ queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.key] })
        },
    })
}

export function useGetContinuityWatchHistoryItem(mediaId: Nullish<number | string>) {
    const serverStatus = useServerStatus()
    return useServerQuery<Continuity_WatchHistoryItemResponse, GetContinuityWatchHistoryItem_Variables>({
        endpoint: API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.endpoint.replace("{id}", String(mediaId)),
        method: API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.methods[0],
        queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.key, String(mediaId)],
        enabled: serverStatus?.settings?.library?.enableWatchContinuity && !!mediaId,
    })
}

export function useGetContinuityWatchHistory() {
    return useServerQuery<Continuity_WatchHistory>({
        endpoint: API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.endpoint,
        method: API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.methods[0],
        queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.key],
        enabled: true,
    })
}

/**
 * Garceslab Anime: an episode card's progress bar (percent, 0 = none), from the
 * episode's own saved position (`positions`, the per-episode route), else the
 * show's watch history when it is for this episode (resume-position.ts).
 */
export function getEpisodePercentageComplete(history: Nullish<Continuity_WatchHistory>, mediaId: number, progressNumber: number, positions?: EpisodePositions) {
    return getSavedEpisodePercent(history, { mediaId, episodeNumber: progressNumber }, positions)
}

export function getEpisodeMinutesRemaining(history: Nullish<Continuity_WatchHistory>, mediaId: number, progressNumber: number, positions?: EpisodePositions) {
    return getSavedEpisodeMinutesLeft(history, { mediaId, episodeNumber: progressNumber }, positions)
}

/** Garceslab Anime: the saved position of each episode of one anime (empty when watch continuity is off). */
export function useGetContinuityEpisodeProgress(mediaId: Nullish<number | string>) {
    const serverStatus = useServerStatus()
    return useServerQuery<Array<Continuity_EpisodeProgress>>({
        endpoint: API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgress.endpoint.replace("{mediaId}", String(mediaId)),
        method: API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgress.methods[0],
        queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgress.key, String(mediaId)],
        enabled: !!serverStatus?.settings?.library?.enableWatchContinuity && !!mediaId && Number(mediaId) > 0,
        muteError: true,
        retry: 1,
    })
}

/** Garceslab Anime: the saved position of each episode of several anime (Continue watching), in one request. */
export function useGetContinuityEpisodeProgressBatch(mediaIds: number[]) {
    const serverStatus = useServerStatus()
    const ids = React.useMemo(() => Array.from(new Set(mediaIds.filter(id => id > 0))).sort((a, b) => a - b).slice(0, 100), [mediaIds])
    return useServerQuery<Continuity_EpisodeProgressByMedia>({
        endpoint: API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgressBatch.endpoint + "?mediaIds=" + ids.join(","),
        method: API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgressBatch.methods[0],
        queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityEpisodeProgressBatch.key, ids.join(",")],
        enabled: !!serverStatus?.settings?.library?.enableWatchContinuity && ids.length > 0,
        muteError: true,
        retry: 1,
    })
}

export function useHandleContinuityWithMediaPlayer(playerRef: React.RefObject<HTMLVideoElement>,
    episodeNumber: Nullish<number>,
    mediaId: Nullish<number | string>,
) {
    const serverStatus = useServerStatus()
    const qc = useQueryClient()

    React.useEffect(() => {
        (async () => {
            await qc.invalidateQueries({ queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistory.key] })
            await qc.invalidateQueries({ queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.key] })
        })()
    }, [episodeNumber ?? 0])

    const { mutate: updateWatchHistory } = useUpdateContinuityWatchHistoryItem()

    function handleUpdateWatchHistory() {
        if (!serverStatus?.settings?.library?.enableWatchContinuity) return

        const duration = playerRef.current?.duration ?? Number.NaN
        const currentTime = playerRef.current?.currentTime ?? Number.NaN

        if (Number.isFinite(duration) && duration > 0 && Number.isFinite(currentTime) && currentTime > 0) {
            logger("CONTINUITY").info("Watch history updated", {
                currentTime: currentTime,
                duration: duration,
            })

            updateWatchHistory({
                options: {
                    currentTime: currentTime,
                    duration: duration,
                    mediaId: Number(mediaId),
                    episodeNumber: episodeNumber ?? 0,
                    kind: "onlinestream",
                },
            })
        }
    }

    return { handleUpdateWatchHistory }
}

export function useHandleCurrentMediaContinuity(mediaId: Nullish<number | string>) {
    const serverStatus = useServerStatus()

    const { data: watchHistory, isLoading: watchHistoryLoading } = useGetContinuityWatchHistoryItem(mediaId)
    // Garceslab Anime: each episode's own position (the watch history keeps only the last episode opened).
    const { data: episodePositions, isLoading: episodePositionsLoading } = useGetContinuityEpisodeProgress(mediaId)

    // The episode's own positions get a bounded wait (EPISODE_POSITIONS_WAIT_MS), then the watch history decides alone.
    const [positionsWaitOver, setPositionsWaitOver] = React.useState(false)
    React.useEffect(() => {
        setPositionsWaitOver(false)
    }, [mediaId])
    React.useEffect(() => {
        if (!episodePositionsLoading) return
        const started = Date.now()
        const timer = setTimeout(() => setPositionsWaitOver(true), episodePositionsWaitMs(true, Date.now() - started))
        return () => clearTimeout(timer)
    }, [episodePositionsLoading, mediaId])
    const waitForPositions = episodePositionsLoading && !positionsWaitOver

    const waitForWatchHistory = (watchHistoryLoading || waitForPositions) && serverStatus?.settings?.library?.enableWatchContinuity

    /** Where to resume the episode (0 = from the start): its own position, else the watch history's (resume-position.ts). */
    function getEpisodeContinuitySeekTo(episodeNumber: Nullish<number>, playerCurrentTime: Nullish<number>, playerDuration: Nullish<number>) {
        if (!serverStatus?.settings?.library?.enableWatchContinuity || !mediaId || !playerDuration || !episodeNumber) return 0
        const item = watchHistory?.found ? watchHistory.item : undefined
        const history = item ? { [Number(mediaId)]: item } : null
        const seekTo = getEpisodeResumePosition(history, { mediaId: Number(mediaId), episodeNumber }, episodePositions, playerDuration)
        if (seekTo > 0) {
            logger("CONTINUITY").info("Found last watched time", { seekTo, episodeNumber, perEpisode: !!episodePositions?.some(p => p.episodeNumber === episodeNumber) })
        }
        return seekTo
    }

    return {
        watchHistory,
        episodePositions,
        waitForWatchHistory,
        shouldWaitForWatchHistory: serverStatus?.settings?.library?.enableWatchContinuity,
        getEpisodeContinuitySeekTo,
    }
}
