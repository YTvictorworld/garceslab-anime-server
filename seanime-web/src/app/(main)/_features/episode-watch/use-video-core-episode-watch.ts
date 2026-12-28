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
 * `onTimeUpdate` returns true once per episode when playback reaches that
 * point and the player should report the episode as completed (the event
 * plugins and playlists hear), unless the user unmarked it.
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
    const reportedRef = React.useRef(false)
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
    }), [requestCompletion, setChoice, setCompletionState])

    // "saved" only once the server confirmed it.
    React.useEffect(() => getCompletionSaveQueue().subscribe((save, outcome) => {
        if (save.key !== keyRef.current) return
        setCompletionState(outcome === "dropped" ? "failed" : "saved")
    }), [setCompletionState])

    // A new episode: a new completion. Leaving it sends a save still waiting for its retry right away.
    React.useEffect(() => {
        requestedRef.current = false
        reportedRef.current = false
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

    const onTimeUpdate = React.useCallback((currentTime: number, videoDuration: number): boolean => {
        const l = latest.current
        if (!l.playbackId) return false
        if (l.autoUpdateProgress && autoCompletionDue({
            currentTime,
            duration: videoDuration,
            endingStart: l.endingStart,
            alreadyRequested: requestedRef.current,
            choice: choiceRef.current,
        })) {
            requestCompletion(completionLogReason(currentTime, videoDuration, l.endingStart))
        }
        if (reportedRef.current || !hasReachedCompletion(currentTime, videoDuration, l.endingStart)) return false
        reportedRef.current = true
        // Unmarked by the user: the server isn't told it completed either, so it doesn't mark it again.
        return choiceRef.current !== "unmarked"
    }, [requestCompletion])

    return { endingStart, onTimeUpdate }
}
