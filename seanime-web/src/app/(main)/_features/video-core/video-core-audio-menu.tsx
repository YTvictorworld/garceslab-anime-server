import { MKVParser_TrackInfo } from "@/api/generated/types"
import { audioSwitchMode } from "@/app/(main)/_features/native-player/audio-switch"
import { currentBrowserMediaEnv } from "@/app/(main)/_features/native-player/browser-playback"
import { nativePlayer_stateAtom, nativePlayer_switchAudioTrackAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
import { isChromiumBased } from "@/lib/utils/browser-detection"
import { vc_audioManager } from "@/app/(main)/_features/video-core/video-core"

import { vc_isFullscreen } from "@/app/(main)/_features/video-core/video-core-atoms"
import { vc_miniPlayer } from "@/app/(main)/_features/video-core/video-core-atoms"
import { vc_videoElement } from "@/app/(main)/_features/video-core/video-core-atoms"
import { vc_containerElement } from "@/app/(main)/_features/video-core/video-core-atoms"
import { VideoCoreControlButtonIcon } from "@/app/(main)/_features/video-core/video-core-control-bar"
import { HlsAudioTrack, vc_hlsAudioTracks, vc_hlsCurrentAudioTrack } from "@/app/(main)/_features/video-core/video-core-hls"
import { VideoCoreMenu, VideoCoreMenuBody, VideoCoreMenuTitle, VideoCoreSettingSelect } from "@/app/(main)/_features/video-core/video-core-menu"
import { vc_dispatchAction } from "@/app/(main)/_features/video-core/video-core.utils"
import { __isElectronDesktop__ } from "@/types/constants"
import { useAtomValue } from "jotai"
import { useSetAtom } from "jotai/react"
import React from "react"
import { LuHeadphones } from "react-icons/lu"

export function VideoCoreAudioMenu() {
    const action = useSetAtom(vc_dispatchAction)
    const isMiniPlayer = useAtomValue(vc_miniPlayer)
    const state = useAtomValue(nativePlayer_stateAtom)
    const audioManager = useAtomValue(vc_audioManager)
    const videoElement = useAtomValue(vc_videoElement)
    const isFullscreen = useAtomValue(vc_isFullscreen)
    const containerElement = useAtomValue(vc_containerElement)
    const [selectedTrack, setSelectedTrack] = React.useState<number | null>(null)

    // Get MKV audio tracks
    const mkvAudioTracks = state.playbackInfo?.mkvMetadata?.audioTracks

    // Get HLS audio tracks
    const hlsAudioTracks = useAtomValue(vc_hlsAudioTracks)
    const hlsCurrentAudioTrack = useAtomValue(vc_hlsCurrentAudioTrack)

    // Determine which audio tracks to use. Garceslab Anime (#100): a playback session lists every
    // audio track of the file as an HLS rendition, so every track can be chosen in any browser.
    const isPlaybackSession = !!state.session && !!state.playbackInfo
    const isHls = (isPlaybackSession || !mkvAudioTracks) && hlsAudioTracks.length > 0
    const audioTracks = isHls ? hlsAudioTracks : (mkvAudioTracks || null)
    // Garceslab Anime (#100): in a browser, the tracks it can't decode, and whether it can switch
    // audio tracks at all (Chrome and Edge can't without a flag: they play one track).
    const browserPlayback = !isHls && state.playbackInfo ? state.browserPlayback : null
    // Garceslab Anime (#100, §9.3): a debrid stream played directly can start again repackaged
    // with another track, so such a browser still gets the track list.
    const switchByRestart = useAtomValue(nativePlayer_switchAudioTrackAtom)
    const inBrowser = !__isElectronDesktop__ && !!state.playbackInfo
    const mode = audioSwitchMode({
        isHls,
        canSwitchAudioTracks: inBrowser ? browserPlayback?.canSwitchAudioTracks : true,
        browserFallback: inBrowser ? currentBrowserMediaEnv(isChromiumBased()).canSwitchAudioTracks : true,
        restartAvailable: !!switchByRestart,
    })
    const browserMainTrack = mode === "restart" || mode === "unavailable"
        ? mkvAudioTracks?.find(t => t.number === browserPlayback?.mainAudioTrack)
        : undefined

    function onAudioChange() {
        setSelectedTrack(audioManager?.getSelectedTrackNumberOrNull?.() ?? null)
    }

    React.useEffect(() => {
        if (!videoElement || !audioManager) return

        videoElement?.audioTracks?.addEventListener?.("change", onAudioChange)
        return () => {
            videoElement?.audioTracks?.removeEventListener?.("change", onAudioChange)
        }
    }, [videoElement, audioManager])

    React.useEffect(() => {
        onAudioChange()
    }, [audioManager])

    // Update selected track when HLS audio track changes
    React.useEffect(() => {
        if (isHls && hlsCurrentAudioTrack !== -1) {
            setSelectedTrack(hlsCurrentAudioTrack)
        }
    }, [hlsCurrentAudioTrack, isHls])

    if (isMiniPlayer || !audioTracks?.length || audioTracks.length === 1) return null

    return (
        <VideoCoreMenu
            name="audio"
            trigger={<VideoCoreControlButtonIcon
                icons={[
                    ["default", LuHeadphones],
                ]}
                state="default"
                className="text-2xl"
                onClick={() => {

                }}
            />}
        >
            <VideoCoreMenuTitle>Audio</VideoCoreMenuTitle>
            <VideoCoreMenuBody>
                {mode === "unavailable" ? (
                    <p className="text-sm text-[--muted] max-w-72 p-2" data-vc-element="audio-menu-browser-note">
                        This browser plays one audio track
                        {browserMainTrack ? <>: <span className="text-white">{audioTrackName(browserMainTrack)}</span></> : null}.
                        To switch the audio, watch on the TV or in an external player.
                    </p>
                ) : <VideoCoreSettingSelect
                    isFullscreen={isFullscreen}
                    containerElement={containerElement}
                    options={audioTracks.map(track => {
                        if (isHls) {
                            // HLS track format
                            const hlsTrack = track as HlsAudioTrack
                            return {
                                label: hlsTrack.name || hlsTrack.language?.toUpperCase() || `Track ${hlsTrack.id + 1}`,
                                value: hlsTrack.id,
                                moreInfo: hlsTrack.language?.toUpperCase(),
                            }
                        } else {
                            // Event track format
                            const eventTrack = track as MKVParser_TrackInfo
                            // With a restart the server converts a track the browser can't play (#100).
                            const unplayable = mode !== "restart" && !!browserPlayback?.unplayableAudioTracks.includes(eventTrack.number)
                            return {
                                label: `${audioTrackName(eventTrack)}${unplayable ? " (can't play here)" : ""}`,
                                value: eventTrack.number,
                                moreInfo: eventTrack.language?.toUpperCase(),
                            }
                        }
                    })}
                    onValueChange={(value: number) => {
                        if (mode === "restart") {
                            // The browser plays one track: the server repackages it with this one.
                            if (value !== browserPlayback?.mainAudioTrack) switchByRestart?.(value)
                            return
                        }
                        audioManager?.selectTrack(value)
                        action({ type: "seek", payload: { time: -1 } })
                    }}
                    value={mode === "restart"
                        ? (browserPlayback?.mainAudioTrack ?? mkvAudioTracks?.[0]?.number ?? 0)
                        : (selectedTrack || 0)}
                />}
            </VideoCoreMenuBody>
        </VideoCoreMenu>
    )
}

function audioTrackName(track: MKVParser_TrackInfo): string {
    return `${track.name || track.language?.toUpperCase() || track.languageIETF?.toUpperCase()}`
}
