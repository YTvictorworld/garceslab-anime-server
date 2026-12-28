import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { playbackRequestErrorText, usePlaybackSessionRequests } from "@/api/hooks/playback_sessions.hooks"
import {
    MKVParser_SubtitleEvent,
    NativePlayer_PlaybackInfo,
    NativePlayer_ServerEvent,
    NativePlayer_SubtitleEventsPayload,
} from "@/api/generated/types"
import { vc_subtitleManager } from "@/app/(main)/_features/video-core/video-core"
import { VideoCore } from "@/app/(main)/_features/video-core/video-core"
import { vc_miniPlayer } from "@/app/(main)/_features/video-core/video-core-atoms"
import { vc_hlsBandwidthKbps } from "@/app/(main)/_features/video-core/video-core-hls"
import { vc_videoElement } from "@/app/(main)/_features/video-core/video-core-atoms"
import { VideoCoreLifecycleState } from "@/app/(main)/_features/video-core/video-core.atoms"
import { clientIdAtom } from "@/app/websocket-provider"
import { Button } from "@/components/ui/button"
import { logger } from "@/lib/helpers/debug"
import { WSEvents } from "@/lib/server/ws-events"
import { isChromiumBased } from "@/lib/utils/browser-detection"
import { __isElectronDesktop__ } from "@/types/constants"
import { useQueryClient } from "@tanstack/react-query"
import { useAtom, useAtomValue, useSetAtom } from "jotai"
import React from "react"
import { toast } from "sonner"
import { useWebsocketMessageListener, useWebsocketSender } from "../../_hooks/handle-websockets"
import { useSkipData } from "../video-core/_lib/aniskip"
import { episodeNotFoundCard } from "@/app/(main)/_features/stream-start/episode-not-found"
import { streamStartStepLabel } from "@/app/(main)/_features/stream-start/stream-start-steps"
import { checkBrowserPlayback, currentBrowserMediaEnv, playbackErrorMessage, sanitizeServerError } from "./browser-playback"
import { bandwidthAfterStall, CodecFailures, decodeFailureEvidence, failingCodec, loadBandwidthKbps, markCodecUnsupported, saveBandwidthKbps } from "./client-profile"
import { getSubtitleEvents, isSubtitleBatchCurrent } from "./native-player-subtitles"
import { ocrTracksToAdd, readyOcrTrackIds } from "./ocr-tracks"
import { backoffDelay, singleFlight } from "./single-flight"
import { episodeKey, restartApplies, runRestart } from "./stream-restart"
import {
    NativePlayerBrowserPlayback,
    nativePlayer_openExternallyAtom,
    nativePlayer_restartStreamAtom,
    nativePlayer_selectQualityAtom,
    nativePlayer_stateAtom,
    nativePlayer_switchAudioTrackAtom,
} from "./native-player.atoms"
import { DIRECT_STALL_HINT, DIRECT_STALL_NOTICE, directQualityChange, directStallAction, sourceKbps } from "./direct-quality"
import { watchVideoStalls } from "./stall-video"
import { keepSessionAlive, sessionEndedMessage, VIEWER_SESSION_TOUCH_MS, type ViewerSessionEnded } from "./session-ended"
import {
    autoPlaysOriginal,
    chosenQuality,
    isOlderDecision,
    loadChosenQuality,
    isPlaybackSessionWatch,
    networkClass,
    type PlaybackQuality,
    requestedQuality,
    saveChosenQuality,
    sessionStreamUrl,
    shouldReloadAfterChange,
    shouldRetryAuto,
    steppedDown,
} from "./playback-quality"
import { useNativePlayerTranslation } from "./use-native-player-translation"

const log = logger("NATIVE PLAYER")

// minimum interval between subtitle event flushes
const SUBTITLE_FLUSH_INTERVAL_MS = 300

// A playback session is asked about every 30 s: it keeps it alive while paused (the server ends
// one nobody asked anything of for 60 s) and, on Auto stepped down to the original, tells when a
// conversion slot is free again (plan §4.4).
const SESSION_CHECK_INTERVAL_MS = 30_000

function browserStorage(): Storage | null {
    try {
        return typeof window !== "undefined" ? window.localStorage : null
    }
    catch {
        return null
    }
}

export function NativePlayer() {
    const qc = useQueryClient()
    const clientId = useAtomValue(clientIdAtom)
    const { sendMessage } = useWebsocketSender()

    const videoElement = useAtomValue(vc_videoElement)
    const [state, setState] = useAtom(nativePlayer_stateAtom)
    const [miniPlayer, setMiniPlayer] = useAtom(vc_miniPlayer)
    const subtitleManager = useAtomValue(vc_subtitleManager)
    const _preserveMiniPlayerRef = React.useRef(false)
    const openExternally = useAtomValue(nativePlayer_openExternallyAtom)
    // The playback whose "can this browser play it?" check is running (#100); a newer event
    // drops the result of an older check.
    const pendingCheckRef = React.useRef<string | null>(null)

    // Playback sessions (#100): the decision, the quality menu, the 30 s check.
    const sessionRequests = usePlaybackSessionRequests()
    const sessionRequestsRef = React.useRef(sessionRequests)
    sessionRequestsRef.current = sessionRequests
    const stateRef = React.useRef(state)
    stateRef.current = state
    const videoElementRef = React.useRef(videoElement)
    videoElementRef.current = videoElement
    const patchFlight = React.useRef(singleFlight())
    const setSelectQuality = useSetAtom(nativePlayer_selectQualityAtom)
    const bandwidthKbps = useAtomValue(vc_hlsBandwidthKbps)

    // Starting the same debrid episode again (#100, §9.3 and §8.5), at the same position.
    const restart = useAtomValue(nativePlayer_restartStreamAtom)
    const restartRef = React.useRef(restart)
    restartRef.current = restart
    const setSwitchAudioTrack = useSetAtom(nativePlayer_switchAudioTrackAtom)
    // Where the restarted episode continues (applied to its "watch" event).
    const pendingResumeRef = React.useRef<{ key: string, currentTime: number, paused: boolean } | null>(null)
    // The episode the automatic retry after a media error was made for (one retry per episode).
    const retriedRef = React.useRef<string | null>(null)
    // The codecs the browser failed on in this page, by episode (stored only after two episodes).
    const codecFailuresRef = React.useRef(new CodecFailures())

    // Garceslab Anime: the server's automatic Spanish translation as a subtitle track.
    const translation = useNativePlayerTranslation({ playbackInfo: state.playbackInfo, subtitleManager, videoElement })

    // AniSkip
    const { data: aniSkipData } = useSkipData(state?.playbackInfo?.media?.idMal, state?.playbackInfo?.episode?.progressNumber ?? -1)

    React.useEffect(() => {
        qc.invalidateQueries({ queryKey: [API_ENDPOINTS.CONTINUITY.GetContinuityWatchHistoryItem.key] })
    }, [state])

    //
    // Subtitle event buffering
    // Accumulate incoming subtitle events and flush them to the subtitle manager
    //

    const subtitleBufferRef = React.useRef<NativePlayer_SubtitleEventsPayload[]>([])
    const subtitleFlushTimerRef = React.useRef<ReturnType<typeof setTimeout> | null>(null)
    const subtitleIdleHandleRef = React.useRef<number | null>(null)
    const subtitleManagerRef = React.useRef(subtitleManager)
    const staleSubtitleManagerRef = React.useRef<typeof subtitleManager>(null)
    const activePlaybackIdRef = React.useRef(state.playbackInfo?.id ?? "")
    const latestSubtitleGenRef = React.useRef(-1)

    const resetSubtitleBuffer = React.useCallback(() => {
        subtitleBufferRef.current = []

        if (subtitleFlushTimerRef.current !== null) {
            clearTimeout(subtitleFlushTimerRef.current)
            subtitleFlushTimerRef.current = null
        }

        if (subtitleIdleHandleRef.current !== null && typeof cancelIdleCallback !== "undefined") {
            cancelIdleCallback(subtitleIdleHandleRef.current)
            subtitleIdleHandleRef.current = null
        }
    }, [])

    const resetSubtitleState = React.useCallback((playbackId: string) => {
        resetSubtitleBuffer()
        if (subtitleManagerRef.current) {
            staleSubtitleManagerRef.current = subtitleManagerRef.current
        }
        subtitleManagerRef.current = null
        activePlaybackIdRef.current = playbackId
        latestSubtitleGenRef.current = -1
    }, [resetSubtitleBuffer])

    const flushSubtitleBuffer = React.useCallback(() => {
        subtitleFlushTimerRef.current = null
        subtitleIdleHandleRef.current = null

        const batches = subtitleBufferRef.current
        if (batches.length === 0) return

        const manager = subtitleManagerRef.current
        if (!manager) {
            // Keep events until VideoCore creates the subtitle manager.
            return
        }

        const playbackId = activePlaybackIdRef.current
        const generationId = latestSubtitleGenRef.current
        const events = getSubtitleEvents(batches, playbackId, generationId)

        subtitleBufferRef.current = []
        if (events.length === 0) return

        // process outside the websocket message handler
        manager.onSubtitleEvents(events).then()
    }, [])

    const scheduleSubtitleFlush = React.useCallback(() => {
        if (subtitleFlushTimerRef.current !== null) return // already scheduled

        // with a deadline so events don't pile up
        if (typeof requestIdleCallback !== "undefined") {
            subtitleIdleHandleRef.current = requestIdleCallback(() => {
                flushSubtitleBuffer()
            }, { timeout: SUBTITLE_FLUSH_INTERVAL_MS })
        }

        // guarantee a flush even if idle callback doesn't fire in time
        subtitleFlushTimerRef.current = setTimeout(() => {
            if (subtitleIdleHandleRef.current !== null) {
                cancelIdleCallback(subtitleIdleHandleRef.current)
                subtitleIdleHandleRef.current = null
            }
            flushSubtitleBuffer()
        }, SUBTITLE_FLUSH_INTERVAL_MS)
    }, [flushSubtitleBuffer])

    React.useEffect(() => {
        if (!subtitleManager) {
            subtitleManagerRef.current = null
            return
        }
        if (subtitleManager === staleSubtitleManagerRef.current) return

        subtitleManagerRef.current = subtitleManager
        staleSubtitleManagerRef.current = null
        if (subtitleBufferRef.current.length > 0) {
            flushSubtitleBuffer()
        }
    }, [subtitleManager, flushSubtitleBuffer])

    // cleanup subtitle buffer timers on unmount
    React.useEffect(() => {
        return () => {
            resetSubtitleBuffer()
        }
    }, [resetSubtitleBuffer])

    //
    // Server events
    //

    useWebsocketMessageListener({
        type: WSEvents.NATIVE_PLAYER,
        onMessage: ({ type, payload }: { type: NativePlayer_ServerEvent, payload: unknown }) => {
            switch (type) {
                // 1. Open and await
                // The server is loading the stream
                case "open-and-await":
                    log.info("Open and await event received", { payload })
                    pendingCheckRef.current = null
                    resetSubtitleState("")
                    _preserveMiniPlayerRef.current = state.active && miniPlayer
                    setState(draft => {
                        draft.active = true
                        // Garceslab Anime: the plain step name, never the debrid service's name.
                        draft.loadingState = streamStartStepLabel(payload as string)
                        draft.playbackInfo = null
                        draft.playbackError = null
                        draft.session = null
                        draft.initialState = null
                        return
                    })
                    if (!_preserveMiniPlayerRef.current) {
                        setMiniPlayer(false)
                    }

                    break
                case "abort-open": {
                    log.info("Abort open event received")
                    pendingCheckRef.current = null
                    resetSubtitleState("")
                    translation.forget()
                    _preserveMiniPlayerRef.current = false
                    // Garceslab Anime: "no release of this episode" closes the player; the episode not
                    // found card says it (abort-open goes only to the client that started).
                    if (!(payload as string) || episodeNotFoundCard.reportAbortOpen(payload)) {
                        setMiniPlayer(true)
                        setState(draft => {
                            draft.active = false
                            draft.loadingState = null
                            draft.playbackInfo = null
                            draft.playbackError = null
                            draft.session = null
                            draft.initialState = null
                            return
                        })
                        break
                    }
                    // The server's error is shown without links or the debrid service's name.
                    const reason = sanitizeServerError(payload as string) || "Unknown error"
                    setState(draft => {
                        draft.loadingState = "An error occurred while loading the stream: " + reason
                        draft.playbackError = reason
                        draft.playbackInfo = null
                        draft.session = null
                        draft.initialState = null
                        return
                    })
                    setTimeout(() => {
                        handleTerminateStream()
                    }, 3000)

                    break
                }
                // 2. Watch
                // We received the playback info
                case "watch": {
                    const playbackInfo = payload as NativePlayer_PlaybackInfo
                    // Not the whole payload: the stream's address carries the server's token.
                    log.info("Watch event received", { id: playbackInfo.id, streamType: playbackInfo.streamType, mimeType: playbackInfo.mimeType })
                    if (__isElectronDesktop__) {
                        applyWatch(playbackInfo, null)
                        break
                    }
                    // A playback session (#100): the server already chose how this browser plays
                    // it (repackaged or converted), so there's nothing to check here.
                    if (isPlaybackSessionWatch(playbackInfo)) {
                        pendingCheckRef.current = null
                        applyWatch(playbackInfo, null)
                        loadSessionDecision(playbackInfo.id)
                        break
                    }
                    // In a browser, first check that it can play the release as it is (#100).
                    pendingCheckRef.current = playbackInfo.id
                    setState(draft => {
                        draft.loadingState = "Checking that this browser can play the episode..."
                        draft.playbackError = null
                        return
                    })
                    checkBrowserPlayback(playbackInfo, currentBrowserMediaEnv(isChromiumBased()))
                        .then(verdict => {
                            if (pendingCheckRef.current !== playbackInfo.id) return
                            pendingCheckRef.current = null
                            if (verdict.playable) {
                                if (verdict.audioNotice) toast.info(verdict.audioNotice, { duration: 8000 })
                                applyWatch(playbackInfo, {
                                    unplayableAudioTracks: verdict.unplayableAudioTracks,
                                    mainAudioTrack: verdict.mainAudioTrack,
                                    canSwitchAudioTracks: verdict.canSwitchAudioTracks,
                                })
                            } else {
                                refuseWatch(playbackInfo, verdict.message)
                            }
                        })
                        .catch(err => {
                            // The check itself failed: let the player try; its own error is shown.
                            log.warning("Browser playback check failed", err)
                            if (pendingCheckRef.current !== playbackInfo.id) return
                            pendingCheckRef.current = null
                            applyWatch(playbackInfo, null)
                        })
                    break
                }
                // 3. Subtitle event (MKV)
                // We receive the subtitle events after the server received the loaded-metadata event.
                // Buffer the events and process them off the main thread
                case "subtitle-event": {
                    let batch: NativePlayer_SubtitleEventsPayload

                    if (payload && typeof payload === "object" && !Array.isArray(payload) && "events" in payload) {
                        batch = payload as NativePlayer_SubtitleEventsPayload
                    } else {
                        const events = Array.isArray(payload)
                            ? payload as MKVParser_SubtitleEvent[]
                            : payload ? [payload as MKVParser_SubtitleEvent] : []
                        batch = {
                            events,
                            playbackId: activePlaybackIdRef.current,
                            generationId: Math.max(latestSubtitleGenRef.current, 0),
                            seekTime: 0,
                        }
                    }

                    if (!isSubtitleBatchCurrent(batch, activePlaybackIdRef.current, latestSubtitleGenRef.current)) {
                        break
                    }

                    const isNewGeneration = batch.generationId > latestSubtitleGenRef.current
                    if (isNewGeneration) {
                        latestSubtitleGenRef.current = batch.generationId
                        resetSubtitleBuffer()
                    }

                    if (!batch.events?.length) break

                    if (isNewGeneration && subtitleManagerRef.current) {
                        subtitleManagerRef.current.onSubtitleEvents(batch.events).then()
                        break
                    }

                    subtitleBufferRef.current.push(batch)
                    scheduleSubtitleFlush()
                }
                    break
                case "error": {
                    const reason = sanitizeServerError((payload as { error: string })?.error)
                    log.error("Error event received", reason)
                    toast.error("An error occurred while playing the stream. " + reason)
                    setState(draft => {
                        draft.playbackError = reason
                        return
                    })
                    break
                }
            }
        },
    })

    //
    // Handlers
    //

    function applyWatch(playbackInfo: NativePlayer_PlaybackInfo, browserPlayback: NativePlayerBrowserPlayback | null) {
        resetSubtitleState(playbackInfo.id)
        const pending = pendingResumeRef.current
        pendingResumeRef.current = null
        const resume = pending && pending.key === episodeKey(playbackInfo) ? { currentTime: pending.currentTime, paused: pending.paused } : null
        setState(draft => {
            draft.playbackInfo = playbackInfo
            draft.loadingState = null
            draft.playbackError = null
            draft.browserPlayback = browserPlayback
            draft.session = null
            draft.initialState = resume
            return
        })
        if (!_preserveMiniPlayerRef.current) {
            setMiniPlayer(false)
        }
        _preserveMiniPlayerRef.current = false
    }

    // The browser can't play this release: show why, and end the stream on the server (its viewing
    // slot is freed) while the message stays until the person closes it.
    function refuseWatch(playbackInfo: NativePlayer_PlaybackInfo, message: string) {
        log.warning("This browser can't play the release", message)
        resetSubtitleState("")
        translation.forget()
        setState(draft => {
            draft.playbackInfo = null
            draft.loadingState = null
            draft.playbackError = message
            draft.browserPlayback = null
            draft.session = null
            draft.initialState = null
            return
        })
        setMiniPlayer(false)
        _preserveMiniPlayerRef.current = false
        sendMessage({
            type: WSEvents.VIDEOCORE,
            payload: {
                clientId: clientId,
                type: "video-terminated",
                payload: {
                    id: playbackInfo.id,
                    clientId: clientId,
                    playerType: "native",
                    playbackType: playbackInfo.streamType,
                },
            },
        })
    }

    //
    // Playback sessions (#100)
    //

    // The session's decision (offered qualities, notice, reasons): the menu and the 30 s check
    // start once it's here. A failed read is tried again, waiting longer each time.
    function loadSessionDecision(sessionId: string, attempt = 0) {
        sessionRequestsRef.current.get(sessionId).then(decision => {
            if (!decision || stateRef.current.playbackInfo?.id !== sessionId) return
            const requested = requestedQuality(browserStorage(), decision.network)
            setState(draft => {
                if (draft.playbackInfo?.id !== sessionId) return
                draft.session = { decision, requested, switching: false }
                return
            })
            // The step-down notices show over the player and stay in "Playback info".
            if (decision.notice) toast.info(decision.notice, { duration: 8000 })
        }).catch(err => {
            log.warning("Couldn't read the playback session", sanitizeServerError(playbackRequestErrorText(err)))
            // Tried again while the session plays: without its decision there is no menu and no
            // 30 s check keeping a paused session alive.
            window.setTimeout(() => {
                if (stateRef.current.playbackInfo?.id === sessionId && !stateRef.current.session) loadSessionDecision(sessionId, attempt + 1)
            }, backoffDelay(attempt))
        })
    }

    // Asks the server for another quality (PATCH): the stream continues from the same position
    // at its new address. automatic: the 30 s check on Auto, not the person. stalled: Auto's
    // original stalled, the server converts from now on (also automatic, but the stream reloads
    // to whatever the server answers, since the session's plan changed).
    async function changeSessionQuality(quality: PlaybackQuality, automatic: boolean, stalled = false) {
        // One PATCH at a time: "switching" is read from React state, which a second click (or
        // the 30 s retry) can read before the first change set it.
        await patchFlight.current.run(() => patchSessionQuality(quality, automatic, stalled))
    }

    async function patchSessionQuality(quality: PlaybackQuality, automatic: boolean, stalled: boolean) {
        const current = stateRef.current
        const sessionId = current.playbackInfo?.id
        const session = current.session
        if (!sessionId || !session || session.switching) return
        const previous = session.requested
        setState(draft => {
            if (draft.session && draft.playbackInfo?.id === sessionId) {
                draft.session.switching = true
                draft.session.requested = quality
            }
            return
        })
        try {
            const decision = await sessionRequestsRef.current.patch(sessionId, stalled ? { quality, originalStalled: true } : { quality })
            if (!decision || stateRef.current.playbackInfo?.id !== sessionId) return
            const video = videoElementRef.current
            const position = { currentTime: video?.currentTime ?? 0, paused: video?.paused ?? false }
            setState(draft => {
                if (!draft.playbackInfo || draft.playbackInfo.id !== sessionId) return
                draft.session = { decision, requested: quality, switching: false }
                if (shouldReloadAfterChange(automatic && !stalled, decision, quality, draft.playbackInfo.streamUrl)) {
                    draft.playbackInfo.streamUrl = sessionStreamUrl(decision.playUrl)
                    draft.initialState = position
                }
                return
            })
            if (decision.notice && (!automatic || stalled || !steppedDown(decision, quality))) toast.info(decision.notice, { duration: 8000 })
        }
        catch (err) {
            setState(draft => {
                if (draft.session && draft.playbackInfo?.id === sessionId) {
                    draft.session.switching = false
                    draft.session.requested = previous
                }
                return
            })
            if (!automatic) {
                toast.error(sanitizeServerError(playbackRequestErrorText(err)) || "The quality couldn't be changed. Try again.")
            }
        }
    }

    // The quality menu: the person's choice is remembered by this browser.
    const selectQuality = React.useCallback((quality: PlaybackQuality) => {
        const session = stateRef.current.session
        if (!session) {
            void selectDirectQuality(quality)
            return
        }
        if (session.switching || patchFlight.current.busy) return
        saveChosenQuality(browserStorage(), networkClass(session.decision.network), quality)
        if (quality === chosenQuality(session.decision, session.requested) && !steppedDown(session.decision, session.requested)) {
            return
        }
        void changeSessionQuality(quality, false)
    }, [])

    // Where the server sees this device: the session says it; during direct play it is asked once
    // per playback (a pick is remembered for that network).
    const networkRef = React.useRef<{ playback: string, network: string } | null>(null)
    async function currentNetwork(): Promise<string> {
        const s = stateRef.current
        if (s.session) return s.session.decision.network
        const playback = s.playbackInfo?.id ?? ""
        if (networkRef.current?.playback === playback) return networkRef.current.network
        try {
            const answer = await sessionRequestsRef.current.network()
            const network = answer?.network ?? "internet"
            networkRef.current = { playback, network }
            return network
        }
        catch {
            return "internet" // the cautious default, as the server's
        }
    }

    // The quality menu during direct play (owner decision 2026-12-27): Original changes nothing;
    // another quality starts the episode again through the server, same release, same moment.
    async function selectDirectQuality(quality: PlaybackQuality) {
        const r = restartForPlaying()
        if (!r) return
        const network = await currentNetwork()
        saveChosenQuality(browserStorage(), networkClass(network), quality)
        const change = directQualityChange(quality)
        if (!change) return
        rememberPosition()
        setState(draft => {
            draft.loadingState = `Switching to ${quality === "auto" ? "Auto" : quality}...`
            return
        })
        void runRestart(() => r.run(change), clearRestartLoading)
    }

    React.useEffect(() => {
        setSelectQuality(() => selectQuality)
        return () => setSelectQuality(null)
    }, [selectQuality])

    // Every 30 s: keep the session alive, refresh its decision and, on Auto stepped down to the
    // original, move to a converted tier once the server has a free conversion slot.
    const sessionId = state.session ? state.playbackInfo?.id ?? null : null
    React.useEffect(() => {
        if (!sessionId) return
        const timer = window.setInterval(async () => {
            try {
                const decision = await sessionRequestsRef.current.get(sessionId)
                if (!decision || stateRef.current.playbackInfo?.id !== sessionId) return
                const session = stateRef.current.session
                if (!session || session.switching) return
                // An answer that left before a quality change and arrived after it is older: ignored.
                if (isOlderDecision(decision, session.decision)) return
                setState(draft => {
                    if (draft.session && draft.playbackInfo?.id === sessionId && !draft.session.switching
                        && !isOlderDecision(decision, draft.session.decision)) {
                        draft.session.decision = decision
                    }
                    return
                })
                if (session.requested === "auto" && steppedDown(decision, "auto")) {
                    const status = await sessionRequestsRef.current.conversionStatus()
                    if (shouldRetryAuto(decision, "auto", status)) {
                        await changeSessionQuality("auto", true)
                    }
                }
            }
            catch (err) {
                log.warning("Playback session check failed", sanitizeServerError(playbackRequestErrorText(err)))
            }
        }, SESSION_CHECK_INTERVAL_MS)
        return () => window.clearInterval(timer)
    }, [sessionId])

    // Auto playing the original: when it stalls (original-stall.ts), the server converts instead,
    // once per session (the server keeps it: asking Auto again stays converted).
    const watchesStalls = !!state.session && state.session.requested === "auto" && autoPlaysOriginal(state.session.decision)
    const stallSessionId = watchesStalls ? sessionId : null
    React.useEffect(() => {
        const video = videoElement
        if (!stallSessionId || !video) return
        return watchVideoStalls(video, watch => {
            log.info("Auto's original stalls; asking the server for a converted quality")
            // Remembered with the bandwidth hint: the next episode on this connection starts
            // converted (hls.js's next measurements replace it, so it doesn't stick).
            // Only when the original's data was arriving: no data says nothing about the speed.
            const hint = watch.mediaArrived ? bandwidthAfterStall(loadBandwidthKbps(browserStorage()), stateRef.current.session?.decision.sourceBitrateKbps) : 0
            if (hint > 0) saveBandwidthKbps(browserStorage(), hint)
            void changeSessionQuality("auto", true, true)
        })
    }, [stallSessionId, videoElement])

    // Direct play that stalls (owner decision 2026-12-27: the connection can't carry the original,
    // e.g. away from home but seen as the LAN): the episode starts again through the server on
    // Auto, converted under the original's bitrate, at the same moment. An Original picked on this
    // network in this browser is respected, with a one-time hint (direct-quality.ts).
    const directStallId = !__isElectronDesktop__ && !state.session && restartApplies(restart, state.playbackInfo, false)
        ? state.playbackInfo?.id ?? null : null
    const stallHintedRef = React.useRef<string | null>(null)
    // One automatic restart per episode: when the server had no conversion slot it plays the
    // original again (with its notice), and a second stall then only gets the hint.
    const stallRestartedRef = React.useRef<string | null>(null)
    React.useEffect(() => {
        const video = videoElement
        if (!directStallId || !video) return
        return watchVideoStalls(video, watch => {
            void (async () => {
                const info = stateRef.current.playbackInfo
                const r = restartForPlaying()
                if (!info || info.id !== directStallId || !r) return
                const network = await currentNetwork()
                // The first network question can take a moment: another episode may play by then.
                if (stateRef.current.playbackInfo?.id !== directStallId) return
                const already = stallRestartedRef.current === episodeKey(info)
                const action = already ? { kind: "hint" as const } : directStallAction(loadChosenQuality(browserStorage(), networkClass(network)))
                if (action.kind === "hint") {
                    if (stallHintedRef.current !== info.id) toast.info(DIRECT_STALL_HINT, { duration: 10000 })
                    stallHintedRef.current = info.id
                    return
                }
                log.info("Direct play stalls; starting again on Auto through the server")
                stallRestartedRef.current = episodeKey(info)
                const hint = watch.mediaArrived ? bandwidthAfterStall(loadBandwidthKbps(browserStorage()), sourceKbps(info.contentLength, info.mkvMetadata?.duration)) : 0
                if (hint > 0) saveBandwidthKbps(browserStorage(), hint)
                toast.info(DIRECT_STALL_NOTICE, { duration: 8000 })
                rememberPosition()
                setState(draft => {
                    draft.loadingState = "Switching to Auto..."
                    return
                })
                void runRestart(() => r.run(action.changes), clearRestartLoading)
            })()
        })
    }, [directStallId, videoElement])

    // The server ended this device's viewer session (another device of the profile, Settings,
    // idle): the player stops and says why instead of playing on what it buffered.
    useWebsocketMessageListener({
        type: WSEvents.VIEWER_SESSION_ENDED,
        onMessage: (payload: ViewerSessionEnded) => {
            const info = stateRef.current.playbackInfo
            const message = sessionEndedMessage(payload, info)
            if (!info || !message) return
            log.info("The server ended this device's viewer session", payload?.reason)
            const video = videoElementRef.current
            if (video) {
                video.pause()
                video.removeAttribute("src")
                video.load()
            }
            refuseWatch(info, message)
        },
    })

    // While the player is open, paused or not, it asks the server something every few minutes: any
    // request counts for this device's viewer session, which otherwise expires after 15 min
    // without one (a paused video makes none) and gives its slot away. A tab paused for two hours
    // stops: it was forgotten, and its slot goes back.
    const touchingPlayback = state.playbackInfo && !__isElectronDesktop__ ? state.playbackInfo.id : ""
    React.useEffect(() => {
        if (!touchingPlayback) return
        let pausedSince: number | null = null
        const timer = window.setInterval(() => {
            const next = keepSessionAlive(!!videoElementRef.current?.paused, pausedSince, Date.now())
            pausedSince = next.pausedSince
            if (next.touch) void sessionRequestsRef.current.touch().catch(() => {})
        }, VIEWER_SESSION_TOUCH_MS)
        return () => window.clearInterval(timer)
    }, [touchingPlayback])

    // The server's OCR tracks of image subtitles (#100 §5.4): a ready one is added as a text track,
    // once per playback; the server says when one changes (playback-ocr). Only for debrid
    // streams (direct play) and playback sessions: the server knows their file.
    const ocrAddedRef = React.useRef<{ playback: string, ids: Set<string> }>({ playback: "", ids: new Set() })
    const ocrPlaybackId = state.playbackInfo && (state.session || state.playbackInfo.streamType === "debrid") ? state.playbackInfo.id : ""
    const loadOcrTracks = React.useCallback(async () => {
        const info = stateRef.current.playbackInfo
        const manager = subtitleManagerRef.current
        if (!info || !manager || __isElectronDesktop__) return
        const playback = info.id
        if (ocrAddedRef.current.playback !== playback) ocrAddedRef.current = { playback, ids: new Set() }
        try {
            const tracks = await sessionRequestsRef.current.ocrTracks(stateRef.current.session ? playback : undefined)
            if (stateRef.current.playbackInfo?.id !== playback) return
            const added = ocrAddedRef.current.ids
            const toAdd = ocrTracksToAdd(tracks, added)
            for (const id of readyOcrTrackIds(tracks, added)) added.add(id)
            for (const t of toAdd) await manager.addFileTrack(t)
        }
        catch (err) {
            log.warning("Couldn't read the OCR tracks", sanitizeServerError(playbackRequestErrorText(err)))
        }
    }, [])
    React.useEffect(() => {
        if (ocrPlaybackId && subtitleManager) void loadOcrTracks()
    }, [ocrPlaybackId, subtitleManager, state.session ? "session" : "", loadOcrTracks])
    useWebsocketMessageListener({
        type: WSEvents.PLAYBACK_OCR,
        onMessage: (payload: { state?: string }) => {
            if (payload?.state === "ready" && ocrPlaybackId) void loadOcrTracks()
        },
    })

    // hls.js's estimate of the speed to this server: the next start's bandwidth hint.
    React.useEffect(() => {
        if (bandwidthKbps > 0) saveBandwidthKbps(browserStorage(), bandwidthKbps)
    }, [bandwidthKbps])

    //
    // Starting the same episode again (#100)
    //

    // The restart action, when it starts the episode playing now (a debrid stream played directly).
    function restartForPlaying() {
        const r = restartRef.current
        return restartApplies(r, stateRef.current.playbackInfo, !!stateRef.current.session) ? r : null
    }

    function rememberPosition() {
        const info = stateRef.current.playbackInfo
        const video = videoElementRef.current
        if (!info) return
        pendingResumeRef.current = { key: episodeKey(info), currentTime: video?.currentTime ?? 0, paused: video?.paused ?? false }
    }

    // A restart that was dropped (another start is still running) leaves the episode playing:
    // the loading text shown for it goes.
    function clearRestartLoading() {
        pendingResumeRef.current = null
        setState(draft => {
            draft.loadingState = null
            return
        })
    }

    // §9.3: another audio track during direct play in a browser that plays only one: the server
    // repackages the file with that track, and the episode continues where it was.
    const switchAudioTrack = React.useCallback((track: number) => {
        const r = restartForPlaying()
        if (!r) return
        rememberPosition()
        setState(draft => {
            draft.loadingState = "Switching the audio track..."
            return
        })
        void runRestart(() => r.run({ audioTrack: track }), clearRestartLoading)
    }, [])

    // Offered whenever the browser can't switch itself, also when its check gave no answer (then
    // what the browser is decides): the menu otherwise took the browser's own switch, which reset
    // the video in Chrome (audio-switch.ts).
    const offersAudioSwitch = !__isElectronDesktop__ && restartApplies(restart, state.playbackInfo, !!state.session)
        && !(state.browserPlayback?.canSwitchAudioTracks ?? currentBrowserMediaEnv(isChromiumBased()).canSwitchAudioTracks)
    React.useEffect(() => {
        setSwitchAudioTrack(offersAudioSwitch ? () => switchAudioTrack : null)
    }, [offersAudioSwitch, switchAudioTrack])

    // §8.5: the browser said it plays the release but fails on it (MediaError 3 or 4): the episode
    // starts again through the server's ladder (repackaged or converted), once per episode. Only
    // with evidence of a decode failure (metadata loaded, or frames decoded) is a codec blamed:
    // the video's when no picture was decoded, else the audio track playing; it is taken out for
    // this restart only, and stored in the profile when it fails again on another episode. An
    // error before the metadata (an HTTP error of the stream) starts again as it was.
    function retryWithoutFailingCodec(code: number | undefined): boolean {
        if (code !== 3 && code !== 4) return false
        const r = restartForPlaying()
        const info = stateRef.current.playbackInfo
        if (!r || !info) return false
        const key = episodeKey(info)
        if (retriedRef.current === key) return false
        const video = videoElementRef.current
        const decoded = video?.getVideoPlaybackQuality?.().totalVideoFrames ?? 0
        let failed = null
        if (decodeFailureEvidence(video?.readyState, decoded)) {
            failed = failingCodec(info.mkvMetadata, !!video && (video.videoWidth > 0 || decoded > 0), stateRef.current.browserPlayback?.mainAudioTrack)
        }
        retriedRef.current = key
        if (failed && codecFailuresRef.current.record(failed, key)) {
            markCodecUnsupported(browserStorage(), failed, Date.now())
        }
        log.warning("The browser failed to play the release; starting it again through the server", failed ?? "no decode evidence")
        rememberPosition()
        setState(draft => {
            draft.playbackError = null
            draft.loadingState = "This browser couldn't play the file as it is. Asking the server for another way..."
            return
        })
        void runRestart(() => r.run(failed ? { withoutCodecs: [failed] } : {}), () => {
            // Not started again: the error is shown as it would have been.
            clearRestartLoading()
            setState(draft => {
                draft.playbackError = playbackErrorMessage(code)
                return
            })
        })
        return true
    }

    // A media element error in a browser, in plain words (the browser's own text is technical).
    function handleVideoError(error: string) {
        if (__isElectronDesktop__) return
        const code = videoElement?.error?.code
        if (retryWithoutFailingCodec(code)) return
        setState(draft => {
            draft.playbackError = code ? playbackErrorMessage(code) : (sanitizeServerError(error) || playbackErrorMessage(undefined))
            return
        })
    }

    function handleOpenExternally() {
        const run = openExternally?.run
        handleTerminateStream()
        if (run) setTimeout(run, 300)
    }

    function handleTerminateStream() {
        const playbackId = state.playbackInfo?.id || ""
        const playbackType = state.playbackInfo?.streamType || ""

        pendingCheckRef.current = null
        resetSubtitleState("")
        translation.forget()

        // Clean up player first
        if (videoElement) {
            log.info("Cleaning up media")
            videoElement.pause()
            videoElement.removeAttribute("src")
            videoElement.load()
        }

        setMiniPlayer(true)
        setState(draft => {
            draft.playbackInfo = null
            draft.playbackError = null
            draft.loadingState = "Ending stream..."
            draft.browserPlayback = null
            draft.session = null
            draft.initialState = null
            return
        })

        setTimeout(() => {
            setState(draft => {
                draft.active = false
                return
            })
        }, 700)

        sendMessage({
            type: WSEvents.VIDEOCORE,
            payload: {
                clientId: clientId,
                type: "video-terminated",
                payload: {
                    id: playbackId,
                    clientId: clientId,
                    playerType: "native",
                    playbackType: playbackType,
                },
            },
        })
    }

    const ps = React.useMemo<VideoCoreLifecycleState>(() => {
        return {
            active: state.active,
            loadingState: state.loadingState,
            playbackError: state.playbackError,
            playbackInfo: state.playbackInfo ? {
                id: state.playbackInfo.id,
                playbackType: state.playbackInfo.streamType,
                streamUrl: state.playbackInfo.streamUrl,
                streamPath: state.playbackInfo.streamPath,
                mkvMetadata: state.playbackInfo.mkvMetadata,
                subtitleTracks: state.playbackInfo.subtitleTracks,
                media: state.playbackInfo.media,
                episode: state.playbackInfo.episode,
                localFile: state.playbackInfo.localFile,
                streamType: isPlaybackSessionWatch(state.playbackInfo) ? "hls" : "native",
                initialState: state.initialState ?? undefined,
            } : null,
        }
    }, [state])

    return (
        <>
            <VideoCore
                id="native-player"
                state={ps}
                aniSkipData={aniSkipData}
                onTerminateStream={handleTerminateStream}
                onError={!__isElectronDesktop__ ? handleVideoError : undefined}
                playbackErrorActions={(!__isElectronDesktop__ && !!openExternally && !!state.playbackError) ? (
                    <Button intent="white-subtle" size="md" onClick={handleOpenExternally}>
                        Open in external player
                    </Button>
                ) : undefined}
            />
        </>
    )
}
