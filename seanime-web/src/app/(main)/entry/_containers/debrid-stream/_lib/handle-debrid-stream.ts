import { HibikeTorrent_AnimeTorrent, HibikeTorrent_BatchEpisodeFiles } from "@/api/generated/types"
import { useDebridStartStream } from "@/api/hooks/debrid.hooks"
import {
    ElectronPlaybackMethod,
    useCurrentDevicePlaybackSettings,
    useExternalPlayerLink,
} from "@/app/(main)/_atoms/playback.atoms"
import { __debridStream_currentSessionAutoSelectAtom } from "@/app/(main)/entry/_containers/debrid-stream/debrid-stream-page"
import { __debridstream_stateAtom } from "@/app/(main)/entry/_containers/torrent-stream/playback-play-pill"
import { ForcePlaybackMethod, useForcePlaybackMethod } from "@/app/(main)/entry/_lib/handle-play-media"
import { chooseStreamPlaybackType, streamsUseBuiltInPlayer } from "@/app/(main)/entry/_lib/stream-playback-type"
import { episodeNotFoundCard } from "@/app/(main)/_features/stream-start/episode-not-found"
import { nativePlayer_openExternallyAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
import { clientIdAtom } from "@/app/websocket-provider"
import { logger } from "@/lib/helpers/debug"
import { __isElectronDesktop__ } from "@/types/constants"
import { useQueryClient } from "@tanstack/react-query"
import { useAtomValue, useSetAtom } from "jotai"
import { useAtom } from "jotai/react"
import React from "react"

type DebridStreamSelectionProps = {
    torrent: HibikeTorrent_AnimeTorrent
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    chosenFileId: string
    batchEpisodeFiles: HibikeTorrent_BatchEpisodeFiles | undefined
    forcePlaybackMethod?: ForcePlaybackMethod
}
type DebridStreamAutoSelectProps = {
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    forcePlaybackMethod?: ForcePlaybackMethod
}

export function useHandleStartDebridStream() {

    const { mutate, isPending } = useDebridStartStream()
    const qc = useQueryClient()

    const { torrentStreamingPlayback, electronPlaybackMethod } = useCurrentDevicePlaybackSettings()
    const { externalPlayerLink } = useExternalPlayerLink()
    const clientId = useAtomValue(clientIdAtom)

    const setCurrentSessionAutoSelect = useSetAtom(__debridStream_currentSessionAutoSelectAtom)

    const [state, setState] = useAtom(__debridstream_stateAtom)

    const { resetForcePlaybackMethod, getForcePlaybackMethod } = useForcePlaybackMethod()

    // Garceslab Anime: the choice is shared with the other stream hook (stream-playback-type.ts);
    // in a browser, "Play in the browser" plays through the server's direct stream (#100).
    const getPlaybackType = React.useCallback((forcePlaybackMethod?: ForcePlaybackMethod) => {
        return chooseStreamPlaybackType({
            isElectronDesktop: __isElectronDesktop__,
            electronUsesBuiltInPlayer: electronPlaybackMethod === ElectronPlaybackMethod.NativePlayer,
            streamingChoice: torrentStreamingPlayback,
            externalPlayerLink,
            force: forcePlaybackMethod,
        })
    }, [externalPlayerLink, torrentStreamingPlayback, electronPlaybackMethod])

    // In a browser playing the stream itself, the player's "can't play this here" message offers
    // to start the same stream in the external player, when a link is set (#100).
    const setOpenExternally = useSetAtom(nativePlayer_openExternallyAtom)
    const rememberOpenExternally = (variables: Parameters<typeof mutate>[0]) => {
        if ((variables as { preload?: boolean }).preload) return // only prepared, not shown
        if (__isElectronDesktop__ || variables.playbackType !== "nativeplayer" || !externalPlayerLink?.length) {
            setOpenExternally(null)
            return
        }
        const { preload: _preload, ...rest } = variables as typeof variables & { preload?: boolean }
        setOpenExternally({ run: () => mutate({ ...rest, playbackType: "externalPlayerLink" } as typeof variables) })
    }

    const handleStreamSelection = (params: DebridStreamSelectionProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        logger("DEBRID STREAM SELECTION").info("Starting debrid stream", params, getPlaybackType(forcePlaybackMethod))
        const variables: Parameters<typeof mutate>[0] = {
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            torrent: params.torrent,
            aniDBEpisode: params.aniDBEpisode,
            fileId: params.chosenFileId,
            playbackType: getPlaybackType(forcePlaybackMethod),
            clientId: clientId || "",
            autoSelect: false,
            batchEpisodeFiles: params.batchEpisodeFiles,
        }
        rememberOpenExternally(variables)
        // Garceslab Anime: the episode not found card may open for this start until its answer
        // ("Try again" runs it again); its HTTP error finds it through `variables`.
        const startId = episodeNotFoundCard.beginStart(() => handleStreamSelection(params), variables)
        mutate(variables, {
            onSuccess: () => {
                episodeNotFoundCard.endStart(startId)
            },
            onError: () => {
                episodeNotFoundCard.endStart(startId)
                setState(null)
            },
        })
    }

    const handleAutoSelectStream = (params: DebridStreamAutoSelectProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        logger("DEBRID STREAM SELECTION").info("Starting debrid stream (auto select)", params, getPlaybackType(forcePlaybackMethod))
        const variables: Parameters<typeof mutate>[0] = {
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            torrent: undefined,
            aniDBEpisode: params.aniDBEpisode,
            fileId: "",
            playbackType: getPlaybackType(forcePlaybackMethod),
            clientId: clientId || "",
            autoSelect: true,
        }
        rememberOpenExternally(variables)
        // Garceslab Anime: as above.
        const startId = episodeNotFoundCard.beginStart(() => handleAutoSelectStream(params), variables)
        mutate(variables, {
            onSuccess: () => {
                episodeNotFoundCard.endStart(startId)
            },
            onError: () => {
                episodeNotFoundCard.endStart(startId)
                setState(null)
                React.startTransition(() => {
                    setCurrentSessionAutoSelect(false)
                })
            },
        })
    }

    return {
        isUsingNativePlayer: streamsUseBuiltInPlayer({
            isElectronDesktop: __isElectronDesktop__,
            electronUsesBuiltInPlayer: electronPlaybackMethod === ElectronPlaybackMethod.NativePlayer,
            streamingChoice: torrentStreamingPlayback,
        }),
        handleStreamSelection,
        handleAutoSelectStream,
        isPending,
    }
}
