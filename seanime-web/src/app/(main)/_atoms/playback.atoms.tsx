import { Nullish } from "@/api/generated/types"
import { useMediastreamActiveOnDevice } from "@/app/(main)/mediastream/_lib/mediastream.atoms"
import { __isElectronDesktop__ } from "@/types/constants"
import { atom } from "jotai"
import { useAtom } from "jotai/react"
import { atomWithStorage } from "jotai/utils"
import { FaShareFromSquare } from "react-icons/fa6"
import { PiVideoFill } from "react-icons/pi"

export const enum ElectronPlaybackMethod {
    NativePlayer = "nativePlayer", // Desktop media player or Integrated player (media streaming)
    Default = "default", // Desktop media player, media streaming or external player link
}

export const __playback_electronPlaybackMethodAtom = atomWithStorage<string>("sea-playback-electron-playback-method",
    ElectronPlaybackMethod.NativePlayer)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

export const enum PlaybackDownloadedMedia {
    Default = "default", // Desktop media player or Integrated player (media streaming)
    ExternalPlayerLink = "externalPlayerLink", // External player link
}


export const playbackDownloadedMediaOptions = [
    {
        label: <div className="flex items-center gap-4 md:gap-2 w-full">
            <PiVideoFill className="text-2xl flex-none" />
            <p className="max-w-[90%]">Desktop media player or Transcoding / Direct Play</p>
        </div>, value: PlaybackDownloadedMedia.Default,
    },
    {
        label: <div className="flex items-center gap-4 md:gap-2 w-full">
            <FaShareFromSquare className="text-2xl flex-none" />
            <p className="max-w-[90%]">External player link</p>
        </div>, value: PlaybackDownloadedMedia.ExternalPlayerLink,
    },
]

// Garceslab Anime: stays "default", which is also how the "Transcoding / Direct Play" choice is
// stored (with media streaming on for the device, the default on phones). Without media streaming
// it is read as the external player link: see useCurrentDevicePlaybackSettings.
export const __playback_downloadedMediaAtom = atomWithStorage<string>("sea-playback-downloaded-media", PlaybackDownloadedMedia.Default)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

export const enum PlaybackTorrentStreaming {
    Default = "default", // Desktop media player
    ExternalPlayerLink = "externalPlayerLink",
    // Garceslab Anime (#100): the browser's own player, through the server's direct stream.
    Browser = "browser",
}

export const playbackTorrentStreamingOptions = [
    {
        label: <div className="flex items-center gap-4 md:gap-2 w-full">
            <PiVideoFill className="text-2xl flex-none" />
            <p className="max-w-[90%]">Play in the browser</p>
        </div>, value: PlaybackTorrentStreaming.Browser,
    },
    {
        label: <div className="flex items-center gap-4 md:gap-2 w-full">
            <PiVideoFill className="text-2xl flex-none" />
            <p className="max-w-[90%]">Desktop media player</p>
        </div>, value: PlaybackTorrentStreaming.Default,
    },
    {
        label: <div className="flex items-center gap-4 md:gap-2 w-full">
            <FaShareFromSquare className="text-2xl flex-none" />
            <p className="max-w-[90%]">External player link</p>
        </div>, value: PlaybackTorrentStreaming.ExternalPlayerLink,
    },
]


// Garceslab Anime: "default" is the desktop media player, which is parked (#143). Since #372 (#100)
// the default is the browser's own player. atomWithStorage only stores a value the person picked
// in Settings: a browser that picked "External player link" there keeps it, but one that only had
// the old default (the external player link, never stored) now plays in the browser. The owner
// chose this (docs/features/browser-playback.md). The desktop app reads "browser" as the external
// player link and uses its built-in player switch (useCurrentDevicePlaybackSettings).
export const __playback_torrentStreamingAtom = atomWithStorage<string>("sea-playback-torrentstream", PlaybackTorrentStreaming.Browser)

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

export function useCurrentDevicePlaybackSettings() {

    const [storedDownloadedMediaPlayback, setDownloadedMediaPlayback] = useAtom(__playback_downloadedMediaAtom)
    const [storedTorrentStreamingPlayback, setTorrentStreamingPlayback] = useAtom(__playback_torrentStreamingAtom)
    const [electronPlaybackMethod, setElectronPlaybackMethod] = useAtom(__playback_electronPlaybackMethodAtom)
    const { activeOnDevice: mediastreamActiveOnDevice } = useMediastreamActiveOnDevice()

    // Garceslab Anime: the desktop media player is parked (#143), so a stored "default" is read as
    // a playable choice. For streaming it was only the desktop player: the external player link.
    // For downloaded media, "default" with media streaming on for this device is how the
    // "Transcoding / Direct Play" choice is stored, so it stays; otherwise the external player link.
    // "Play in the browser" (#100) means nothing in the desktop app, which has its built-in player
    // switch: there it reads as the external player link, the default before.
    const torrentStreamingPlayback = storedTorrentStreamingPlayback === PlaybackTorrentStreaming.Default
        || (__isElectronDesktop__ && storedTorrentStreamingPlayback === PlaybackTorrentStreaming.Browser)
        ? PlaybackTorrentStreaming.ExternalPlayerLink
        : storedTorrentStreamingPlayback
    const downloadedMediaPlayback = storedDownloadedMediaPlayback === PlaybackDownloadedMedia.Default && mediastreamActiveOnDevice === false
        ? PlaybackDownloadedMedia.ExternalPlayerLink
        : storedDownloadedMediaPlayback

    return {
        downloadedMediaPlayback,
        setDownloadedMediaPlayback,
        torrentStreamingPlayback,
        setTorrentStreamingPlayback,
        electronPlaybackMethod,
        setElectronPlaybackMethod,
    }
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

export const __playback_externalPlayerLink = atomWithStorage<string>("sea-playback-external-player-link", "")
export const __playback_externalPlayerLink_encodePath = atomWithStorage<boolean>("sea-playback-external-player-link-encode-path", false)

export function useExternalPlayerLink() {
    const [externalPlayerLink, setExternalPlayerLink] = useAtom(__playback_externalPlayerLink)
    const [encodePath, setEncodePath] = useAtom(__playback_externalPlayerLink_encodePath)
    return {
        externalPlayerLink,
        setExternalPlayerLink,
        encodePath,
        setEncodePath,
    }
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

const __playback_playNext = atom<number | null>(null)

export function usePlayNext() {
    const [playNext, _setPlayNext] = useAtom(__playback_playNext)

    function setPlayNext(ep: Nullish<number>, callback: () => void) {
        if (!ep) return
        _setPlayNext(ep)
        callback()
    }

    return {
        playNext,
        setPlayNext,
        resetPlayNext: () => _setPlayNext(null),
    }
}
