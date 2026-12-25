import { NativePlayer_PlaybackInfo } from "@/api/generated/types"
import { atom } from "jotai"
import { atomWithImmer } from "jotai-immer"

/** What the browser's "can it play this release?" check found (#100), for the audio menu. */
export type NativePlayerBrowserPlayback = {
    /** Audio track numbers this browser can't decode. */
    unplayableAudioTracks: number[]
    /** The one audio track a browser without audio track switching plays. */
    mainAudioTrack: number | null
    canSwitchAudioTracks: boolean
}

export type NativePlayerState = {
    active: boolean
    playbackInfo: NativePlayer_PlaybackInfo | null
    playbackError: string | null
    loadingState: string | null
    /** Set in a browser once the check passed; null on the desktop app. */
    browserPlayback?: NativePlayerBrowserPlayback | null
}

export const nativePlayer_initialState: NativePlayerState = {
    active: false,
    playbackInfo: null,
    playbackError: null,
    loadingState: null,
    browserPlayback: null,
}

export const nativePlayer_stateAtom = atomWithImmer<NativePlayerState>(nativePlayer_initialState)

/**
 * Starts the stream the browser's player is showing again in the external player (set by the
 * torrent and debrid stream start in a browser, when an external player link is set): the
 * "Open in external player" button under a "can't play this here" message.
 */
export const nativePlayer_openExternallyAtom = atom<{ run: () => void } | null>(null)
