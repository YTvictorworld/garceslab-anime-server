// Garceslab Anime: wires the server's translated subtitle track (native-player-translation.ts) into
// the browser's player: the server's events, the subtitle manager and the video element.

import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { buildSeaQuery } from "@/api/client/requests"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { NativePlayer_PlaybackInfo, SubTranslate_JobStatus, SubTranslate_Lines } from "@/api/generated/types"
import { VideoCoreSubtitleManager } from "@/app/(main)/_features/video-core/video-core-subtitles"
import { vc_settings } from "@/app/(main)/_features/video-core/video-core.atoms"
import { logger } from "@/lib/helpers/debug"
import { WSEvents } from "@/lib/server/ws-events"
import {
    BoundAnnouncement,
    NativePlayerSubtitleTranslationPayload,
    resolveAnnouncement,
    SubTranslateChunkEvent,
} from "@/lib/subtranslate/player-track"
import { useAtomValue } from "jotai"
import React from "react"
import { useWebsocketMessageListener } from "../../_hooks/handle-websockets"
import { TranslatedTrackDeps, TranslatedTrackSession } from "./native-player-translation"

const log = logger("NATIVE PLAYER TRANSLATION")
const E = API_ENDPOINTS.SUBTRANSLATE

function jobPath(endpoint: string, jobId: string) {
    return endpoint.replace("{id}", encodeURIComponent(jobId))
}

/**
 * The translated track of the playback being shown. Returns `forget`, called when a new stream
 * starts or the player closes (the server's state of the previous one no longer applies).
 */
export function useNativePlayerTranslation({ playbackInfo, subtitleManager, videoElement }: {
    playbackInfo: NativePlayer_PlaybackInfo | null | undefined
    subtitleManager: VideoCoreSubtitleManager | null
    videoElement: HTMLVideoElement | null
}) {
    const password = useAtomValue(serverAuthTokenAtom)
    const settings = useAtomValue(vc_settings)

    // Read when the session asks, so new values apply without a new session.
    const passwordRef = React.useRef(password)
    passwordRef.current = password
    const settingsRef = React.useRef(settings)
    settingsRef.current = settings

    // The server's latest state for the stream being started or played, and the session made from it.
    const [announcement, setAnnouncement] = React.useState<BoundAnnouncement | null>(null)
    const [active, setActive] = React.useState<{ session: TranslatedTrackSession, playbackId: string } | null>(null)
    // The same, for the websocket handlers and the clean-ups.
    const sessionRef = React.useRef<{ session: TranslatedTrackSession, playbackId: string } | null>(null)

    const deps = React.useMemo<TranslatedTrackDeps>(() => ({
        fetchLines: (jobId, since, gap) => buildSeaQuery<SubTranslate_Lines>({
            endpoint: jobPath(E.GetSubtitleTranslationLines.endpoint, jobId),
            method: "GET",
            params: { since, gap },
            password: passwordRef.current,
        }),
        fetchStatus: jobId => buildSeaQuery<SubTranslate_JobStatus>({
            endpoint: jobPath(E.GetSubtitleTranslationJob.endpoint, jobId),
            method: "GET",
            password: passwordRef.current,
        }),
        sendPosition: (jobId, position, paused) => buildSeaQuery<boolean>({
            endpoint: jobPath(E.SetSubtitleTranslationPosition.endpoint, jobId),
            method: "POST",
            data: { position, paused },
            password: passwordRef.current,
        }),
        preferences: () => ({
            preferredSubtitleLanguage: settingsRef.current.preferredSubtitleLanguage,
            preferredSubtitleBlacklist: settingsRef.current.preferredSubtitleBlacklist,
        }),
        setTimer: (fn, ms) => setTimeout(fn, ms),
        clearTimer: handle => clearTimeout(handle as ReturnType<typeof setTimeout>),
        log: (message, ...args) => log.info(message, ...args),
    }), [])

    const disposeSession = React.useCallback(() => {
        sessionRef.current?.session.dispose()
        sessionRef.current = null
        setActive(null)
    }, [])

    const forget = React.useCallback(() => {
        disposeSession()
        setAnnouncement(null)
    }, [disposeSession])

    // Dispose on unmount.
    React.useEffect(() => disposeSession, [disposeSession])

    useWebsocketMessageListener<NativePlayerSubtitleTranslationPayload>({
        type: WSEvents.NATIVE_PLAYER_SUBTITLE_TRANSLATION,
        onMessage: payload => {
            log.info("Translation state received", { state: payload?.subtitleTranslation?.state, jobId: payload?.subtitleTranslation?.jobId })
            setAnnouncement(payload ? { payload, playbackId: null } : null)
        },
    })

    useWebsocketMessageListener<SubTranslate_JobStatus>({
        type: WSEvents.SUBTITLE_TRANSLATION,
        onMessage: payload => sessionRef.current?.session.onStatus(payload),
    })

    useWebsocketMessageListener<SubTranslateChunkEvent>({
        type: WSEvents.SUBTITLE_TRANSLATION_CHUNK,
        onMessage: payload => sessionRef.current?.session.onChunk(payload),
    })

    // The session of the playback shown: made when the server's state matches its episode.
    const playbackId = playbackInfo?.id ?? ""
    const mediaId = playbackInfo?.media?.id
    const episodeNumber = playbackInfo?.episode?.episodeNumber
    const progressNumber = playbackInfo?.episode?.progressNumber
    React.useEffect(() => {
        const { next, status } = resolveAnnouncement(announcement, playbackId, mediaId, { episodeNumber, progressNumber })
        if (next !== announcement) setAnnouncement(next) // taken by this playback, or dropped for another
        const current = sessionRef.current
        // Another playback, or a newer state of this one that names another job (or none): the
        // old track goes. "open-and-await" isn't the moment: the server sends it again while the
        // stream loads, after this state may already have come.
        if (current && (current.playbackId !== playbackId || (status && current.session.jobId !== status.jobId) || (!next && playbackId))) {
            disposeSession()
        }
        if (!status || sessionRef.current) return
        const session = TranslatedTrackSession.from(status, deps)
        if (!session) return
        log.info("Adding the translated subtitle track", { jobId: session.jobId })
        sessionRef.current = { session, playbackId }
        setActive(sessionRef.current)
    }, [playbackId, mediaId, episodeNumber, progressNumber, announcement, deps, disposeSession])

    // The track in the current subtitle manager (a new manager gets it again).
    const session = active?.session ?? null
    React.useEffect(() => {
        if (!session || !subtitleManager) return
        void session.attach(subtitleManager)
        return () => session.detach(subtitleManager)
    }, [session, subtitleManager])

    // Position: the automatic switch, and seeks/pauses for the server's order of work.
    React.useEffect(() => {
        if (!session || !videoElement) return
        const onTime = () => session.onTimeUpdate(videoElement.currentTime, performance.now())
        const onPosition = () => session.onPosition(videoElement.currentTime, videoElement.paused)
        videoElement.addEventListener("timeupdate", onTime)
        videoElement.addEventListener("seeked", onPosition)
        videoElement.addEventListener("pause", onPosition)
        videoElement.addEventListener("play", onPosition)
        return () => {
            videoElement.removeEventListener("timeupdate", onTime)
            videoElement.removeEventListener("seeked", onPosition)
            videoElement.removeEventListener("pause", onPosition)
            videoElement.removeEventListener("play", onPosition)
        }
    }, [session, videoElement])

    return { forget }
}
