import { NativePlayer_PlaybackInfo, Playback_PlaybackSession } from "@/api/generated/types"
import { atom } from "jotai"
import { atomWithImmer } from "jotai-immer"
import type { ProfileCodec } from "./client-profile"
import type { PlaybackQuality } from "./playback-quality"

/** What the browser's "can it play this release?" check found (#100), for the audio menu. */
export type NativePlayerBrowserPlayback = {
    /** Audio track numbers this browser can't decode. */
    unplayableAudioTracks: number[]
    /** The one audio track a browser without audio track switching plays. */
    mainAudioTrack: number | null
    canSwitchAudioTracks: boolean
}

/**
 * A playback session (#100): the server repackages or converts the episode and the browser plays
 * its HLS stream. Set when the "watch" event is one; null for a file played as it is.
 */
export type NativePlayerSession = {
    /** The server's decision (quality, offered qualities, reasons, notice, network). */
    decision: Playback_PlaybackSession
    /** The quality this player asked for (the person's choice, else the network's default). */
    requested: PlaybackQuality
    /** A new quality was asked for and the answer hasn't come yet. */
    switching: boolean
}

export type NativePlayerState = {
    active: boolean
    playbackInfo: NativePlayer_PlaybackInfo | null
    playbackError: string | null
    loadingState: string | null
    /** Set in a browser once the check passed; null on the desktop app. */
    browserPlayback?: NativePlayerBrowserPlayback | null
    /** The playback session being played (#100), null otherwise. */
    session?: NativePlayerSession | null
    /** Where a reloaded stream continues (a quality change keeps the position). */
    initialState?: { currentTime: number, paused: boolean } | null
}

export const nativePlayer_initialState: NativePlayerState = {
    active: false,
    playbackInfo: null,
    playbackError: null,
    loadingState: null,
    browserPlayback: null,
    session: null,
    initialState: null,
}

export const nativePlayer_stateAtom = atomWithImmer<NativePlayerState>(nativePlayer_initialState)

/**
 * Starts the stream the browser's player is showing again in the external player (set by the
 * torrent and debrid stream start in a browser, when an external player link is set): the
 * "Open in external player" button under a "can't play this here" message.
 */
export const nativePlayer_openExternallyAtom = atom<{ run: () => void } | null>(null)

/** The quality menu's action (set by the browser's player while it plays a playback session). */
export const nativePlayer_selectQualityAtom = atom<((quality: PlaybackQuality) => void) | null>(null)

/**
 * Starts the debrid stream the browser's player is showing again with changes (#100): another
 * audio track (§9.3), or the same request after the browser failed on a codec it said it plays
 * (§8.5; the codec is taken out of the stored capability profile first). Set by the debrid start
 * in a browser ("browser" playback type); null otherwise.
 */
export type NativePlayerRestart = {
    /** Which episode it starts (the player checks it is the one playing). */
    mediaId: number
    episodeNumber: number
    /** withoutCodecs: codecs taken out of the capability profile for this start (in memory). */
    /** Resolves false when it was dropped (another start is still running). */
    /** quality: another quality picked during direct play; originalStalled: direct play stalled (#100). */
    run: (changes: { audioTrack?: number, withoutCodecs?: ProfileCodec[], quality?: string, originalStalled?: boolean }) => Promise<boolean>
}
export const nativePlayer_restartStreamAtom = atom<NativePlayerRestart | null>(null)

/** The audio menu's action during direct play in a browser that plays one track (§9.3). */
export const nativePlayer_switchAudioTrackAtom = atom<((track: number) => void) | null>(null)
