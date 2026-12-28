import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { logger } from "@/lib/helpers/debug"
import { atom, useSetAtom } from "jotai"
import React from "react"
import { flushCompletionSaves, getCompletionSaveQueue, saveEpisodeCompletion } from "./completion-save"
import { autoCompletionDue, completionLogReason, type CompletionMark, hasReachedCompletion, type UserWatchedChoice } from "./mark-watched"
import { episodeEndingStart, episodeOpeningEnd } from "./up-next"

const log = logger("EPISODE WATCHED")

export type VideoCoreEpisodeWatchActions = {
    /** "Mark as watched and continue": the same retried save as the automatic one, even after an unmark. */
    markCompleted: () => void
    /** The player's eye: after a mark or an unmark, no automatic save for this episode. */
    setChoice: (choice: UserWatchedChoice) => void
    /** The eye unmarked the episode: drop its automatic save. Resolves once no request for it is out. */
    cancelCompletion: () => Promise<void>
    /** The unmark failed: queue again the automatic save it dropped. */
    requeueCompletion: () => void
    /** When the player last told the server the episode completed without keepProgress (ms), or null. */
    lastCompletedReportAt: () => number | null
}

/** The playing episode as the eye, the "Mark as watched" prompt and the Up next card see it. */
export type VideoCoreEpisodeWatchState = {
    playbackId: string
    mediaId: number
    /** The episode's number in the list progress. */
    episodeNumber: number
    totalEpisodes: number
    /** A main episode of an anime with an AniList id: it has an eye and a "watched" save. */
    markable: boolean
    endingStart: number | null
    openingEnd: number | null
    completion: CompletionMark
    choice: UserWatchedChoice
    actions: VideoCoreEpisodeWatchActions
}

export const vc_episodeWatch = atom<VideoCoreEpisodeWatchState | null>(null)

/** The Up next card's state for the end of the video (endOfVideoAction): played already, or cancelled for good. */
export type VideoCoreUpNextRun = { playbackId: string | null, triggered: boolean, dismissedForGood: boolean }
export const vc_upNextRun = atom<VideoCoreUpNextRun>({ playbackId: null, triggered: false, dismissedForGood: false })

type PlaybackInfoLike = {
    id: string
    media?: { id: number, idMal?: number, episodes?: number } | null
    episode?: { progressNumber?: number, type?: string } | null
} | null | undefined

type ChapterCue = { startTime: number, endTime: number, text: string }
type SkipData = {
    op?: { interval?: { startTime: number, endTime?: number } | null } | null
    ed?: { interval?: { startTime: number, endTime?: number } | null } | null
} | null | undefined

/**
 * Garceslab Anime: the playing episode's "watched" state in the web player
 * (docs/features/web-episode-watching.md). The episode is saved as watched
 * once playback reaches the start of its ending credits or 85 %, whichever
 * comes first (never earlier, never when leaving), through the retried queue
 * of completion-save.tsx. The user's own choice with the player's eye wins
 * over the automatic save for the rest of the playback.
 *
 * `onTimeUpdate` says whether playback has reached that point (the player
 * then reports the episode as completed once: the event plugins, playlists and
 * the server hear) and whether that report must keep the list progress (the
 * user unmarked the episode). `onCompletedReported` records the report.
 */
export function useVideoCoreEpisodeWatch(playbackInfo: PlaybackInfoLike, chapterCues: ChapterCue[] | undefined, skipData: SkipData, duration: number) {
    const serverStatus = useServerStatus()
    const autoUpdateProgress = serverStatus?.settings?.library?.autoUpdateProgress !== false
    const setState = useSetAtom(vc_episodeWatch)

    const playbackId = playbackInfo?.id ?? ""
    const mediaId = playbackInfo?.media?.id ?? 0
    const episodeNumber = playbackInfo?.episode?.progressNumber ?? 0
    const episodeType = playbackInfo?.episode?.type
    const markable = mediaId > 0 && episodeNumber > 0 && (!episodeType || episodeType === "main")

    const endingStart = React.useMemo(() => episodeEndingStart(chapterCues, skipData?.ed, duration), [chapterCues, skipData?.ed, duration])
    const openingEnd = React.useMemo(() => episodeOpeningEnd(chapterCues, skipData?.op), [chapterCues, skipData?.op])

    const [completion, setCompletion] = React.useState<{ playbackId: string, state: CompletionMark }>({ playbackId: "", state: "idle" })
    const completionState: CompletionMark = completion.playbackId === playbackId ? completion.state : "idle"
    const [choice, setChoiceState] = React.useState<UserWatchedChoice>("none")

    const requestedRef = React.useRef(false)
    const reportedAtRef = React.useRef<number | null>(null)
    const keyRef = React.useRef<string | null>(null)
    const choiceRef = React.useRef<UserWatchedChoice>("none")
    const choiceEpisodeRef = React.useRef<string | null>(null)
    const latest = React.useRef({ playbackId, mediaId, episodeNumber, markable, playbackInfo, autoUpdateProgress, endingStart })
    latest.current = { playbackId, mediaId, episodeNumber, markable, playbackInfo, autoUpdateProgress, endingStart }

    const setCompletionState = React.useCallback((state: CompletionMark) => {
        setCompletion({ playbackId: latest.current.playbackId, state })
    }, [])

    const requestCompletion = React.useCallback((reason: string, explicit = false) => {
        const l = latest.current
        if (!l.markable || (!explicit && requestedRef.current)) return
        requestedRef.current = true
        log.info(`Episode ${l.episodeNumber} of ${l.mediaId} completed (${reason}), saving it as watched`)
        const key = saveEpisodeCompletion({
            mediaId: l.mediaId,
            malId: l.playbackInfo?.media?.idMal || undefined,
            episodeNumber: l.episodeNumber,
            totalEpisodes: l.playbackInfo?.media?.episodes || 0,
            // The automatic save never moves the progress back (a rewatch of an earlier episode).
            auto: !explicit,
        })
        keyRef.current = key
        setCompletionState(getCompletionSaveQueue().isPending(key) ? "pending" : "saved")
    }, [setCompletionState])

    const setChoice = React.useCallback((next: UserWatchedChoice) => {
        choiceRef.current = next
        setChoiceState(next)
    }, [])

    const actions = React.useMemo<VideoCoreEpisodeWatchActions>(() => ({
        markCompleted: () => {
            setChoice("marked")
            requestCompletion("marked by the user", true)
        },
        setChoice,
        cancelCompletion: async () => {
            const key = keyRef.current
            keyRef.current = null
            setCompletionState("idle")
            if (key) await getCompletionSaveQueue().cancel(key)
        },
        requeueCompletion: () => requestCompletion("unmark failed, saving again", true),
        lastCompletedReportAt: () => reportedAtRef.current,
    }), [requestCompletion, setChoice, setCompletionState])

    // "saved" only once the server confirmed it.
    React.useEffect(() => getCompletionSaveQueue().subscribe((save, outcome) => {
        if (save.key !== keyRef.current) return
        if (outcome === "cancelled") {
            keyRef.current = null
            setCompletionState("idle")
            return
        }
        setCompletionState(outcome === "dropped" ? "failed" : "saved")
    }), [setCompletionState])

    // A new episode: a new completion. Leaving it sends a save still waiting for its retry right away.
    React.useEffect(() => {
        requestedRef.current = false
        reportedAtRef.current = null
        keyRef.current = null
        // The same episode again (a new stream of it) keeps the user's choice.
        const episodeKey = `${latest.current.mediaId}|${latest.current.episodeNumber}`
        if (episodeKey !== choiceEpisodeRef.current) setChoice("none")
        choiceEpisodeRef.current = episodeKey
        setCompletionState("idle")
        if (!playbackId) return
        return () => {
            flushCompletionSaves("left the episode")
        }
    }, [playbackId, setChoice, setCompletionState])

    React.useEffect(() => {
        if (!playbackId) {
            setState(null)
            return
        }
        setState({
            playbackId,
            mediaId,
            episodeNumber,
            totalEpisodes: playbackInfo?.media?.episodes || 0,
            markable,
            endingStart,
            openingEnd,
            completion: completionState,
            choice,
            actions,
        })
    }, [playbackId, mediaId, episodeNumber, markable, endingStart, openingEnd, completionState, choice, actions, playbackInfo?.media?.episodes, setState])

    React.useEffect(() => () => setState(null), [setState])

    const onTimeUpdate = React.useCallback((currentTime: number, videoDuration: number): { reached: boolean, keepProgress: boolean } => {
        const l = latest.current
        if (!l.playbackId) return { reached: false, keepProgress: false }
        if (l.autoUpdateProgress && autoCompletionDue({
            currentTime,
            duration: videoDuration,
            endingStart: l.endingStart,
            alreadyRequested: requestedRef.current,
            choice: choiceRef.current,
        })) {
            requestCompletion(completionLogReason(currentTime, videoDuration, l.endingStart))
        }
        return {
            reached: hasReachedCompletion(currentTime, videoDuration, l.endingStart),
            // Unmarked by the user: the server must not mark it again when told it completed.
            keepProgress: choiceRef.current === "unmarked",
        }
    }, [requestCompletion])

    const onCompletedReported = React.useCallback((keepProgress: boolean) => {
        if (!keepProgress) reportedAtRef.current = Date.now()
    }, [])

    return { endingStart, onTimeUpdate, onCompletedReported }
}
