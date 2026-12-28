import { HibikeTorrent_AnimeTorrent, HibikeTorrent_BatchEpisodeFiles } from "@/api/generated/types"
import { useTorrentstreamStartStream } from "@/api/hooks/torrentstream.hooks"
import {
    ElectronPlaybackMethod,
    useCurrentDevicePlaybackSettings,
    useExternalPlayerLink,
} from "@/app/(main)/_atoms/playback.atoms"
import { useAutoPlaySelectedTorrent, useTorrentstreamAutoplay } from "@/app/(main)/_features/autoplay/autoplay"
import { getBatchSelectionParams } from "@/app/(main)/_features/autoplay/batches.ts"
import { usePlaylistManager } from "@/app/(main)/_features/playlists/_containers/global-playlist-manager"
import { useWebsocketMessageListener } from "@/app/(main)/_hooks/handle-websockets"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import {
    __torrentstream__isLoadedAtom,
    __torrentstream__loadingStateAtom,
    TorrentStreamEvents,
} from "@/app/(main)/entry/_containers/torrent-stream/playback-play-pill"
import {
    __torrentStream_autoSelectFileAtom,
    __torrentStream_currentSessionAutoSelectAtom,
} from "@/app/(main)/entry/_containers/torrent-stream/torrent-stream-page"
import { ForcePlaybackMethod, useForcePlaybackMethod } from "@/app/(main)/entry/_lib/handle-play-media"
import { chooseStreamPlaybackType, streamsUseBuiltInPlayer } from "@/app/(main)/entry/_lib/stream-playback-type"
import { episodeNotFoundCard } from "@/app/(main)/_features/stream-start/episode-not-found"
import { nativePlayer_openExternallyAtom, nativePlayer_restartStreamAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
import { clientIdAtom } from "@/app/websocket-provider"
import { logger } from "@/lib/helpers/debug"
import { WSEvents } from "@/lib/server/ws-events"
import { __isElectronDesktop__ } from "@/types/constants"
import { useQueryClient } from "@tanstack/react-query"
import { useAtomValue } from "jotai"
import { useSetAtom } from "jotai/react"
import React from "react"

type ManualTorrentStreamSelectionProps = {
    torrent: HibikeTorrent_AnimeTorrent
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    chosenFileIndex: number | undefined | null
    batchEpisodeFiles: HibikeTorrent_BatchEpisodeFiles | undefined
    preload?: boolean
}
type AutoSelectTorrentStreamProps = {
    mediaId: number
    episodeNumber: number
    aniDBEpisode: string
    preload?: boolean
}

export function useHandleStartTorrentStream() {

    const { mutate, isPending } = useTorrentstreamStartStream()
    const qc = useQueryClient()

    const setLoadingState = useSetAtom(__torrentstream__loadingStateAtom)
    const setIsLoaded = useSetAtom(__torrentstream__isLoadedAtom)
    const { torrentStreamingPlayback, electronPlaybackMethod } = useCurrentDevicePlaybackSettings()
    const { externalPlayerLink } = useExternalPlayerLink()
    const clientId = useAtomValue(clientIdAtom)

    const setCurrentSessionAutoSelect = useSetAtom(__torrentStream_currentSessionAutoSelectAtom)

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
    // A torrent stream can't be started again with another request (only debrid starts can, #100).
    const setRestart = useSetAtom(nativePlayer_restartStreamAtom)
    const rememberOpenExternally = (variables: Parameters<typeof mutate>[0]) => {
        if ((variables as { preload?: boolean }).preload) return // only prepared, not shown
        setRestart(null)
        if (__isElectronDesktop__ || variables.playbackType !== "nativeplayer" || !externalPlayerLink?.length) {
            setOpenExternally(null)
            return
        }
        const { preload: _preload, ...rest } = variables as typeof variables & { preload?: boolean }
        setOpenExternally({ run: () => mutate({ ...rest, playbackType: "externalPlayerLink" } as typeof variables) })
    }

    const handleStreamSelection = (params: ManualTorrentStreamSelectionProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        logger("TORRENT STREAM SELECTION").info("Starting torrent stream", params, getPlaybackType(forcePlaybackMethod))
        const variables: Parameters<typeof mutate>[0] = {
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            torrent: params.torrent,
            aniDBEpisode: params.aniDBEpisode,
            autoSelect: false,
            fileIndex: params.chosenFileIndex ?? undefined,
            playbackType: getPlaybackType(forcePlaybackMethod),
            clientId: clientId || "",
            batchEpisodeFiles: params.batchEpisodeFiles,
            preload: params.preload,
        }
        rememberOpenExternally(variables)
        // Garceslab Anime: the episode not found card may open for this start until its answer
        // ("Try again" runs it again). A prepared next episode isn't registered: it never opens it.
        const startId = params.preload ? null : episodeNotFoundCard.beginStart(() => handleStreamSelection(params), variables)
        mutate(variables, {
            onSuccess: () => {
                // setLoadingState(null)
                episodeNotFoundCard.endStart(startId)
            },
            onError: () => {
                episodeNotFoundCard.endStart(startId)
                setLoadingState(null)
                setIsLoaded(false)
            },
        })
    }

    const handleAutoSelectStream = (params: AutoSelectTorrentStreamProps) => {
        const forcePlaybackMethod = getForcePlaybackMethod()
        resetForcePlaybackMethod()
        logger("TORRENT STREAM SELECTION").info("Starting torrent stream (auto select)", params, getPlaybackType(forcePlaybackMethod))
        const variables: Parameters<typeof mutate>[0] = {
            mediaId: params.mediaId,
            episodeNumber: params.episodeNumber,
            aniDBEpisode: params.aniDBEpisode,
            autoSelect: true,
            torrent: undefined,
            playbackType: getPlaybackType(forcePlaybackMethod),
            clientId: clientId || "",
            preload: params.preload,
        }
        rememberOpenExternally(variables)
        // Garceslab Anime: as above.
        const startId = params.preload ? null : episodeNotFoundCard.beginStart(() => handleAutoSelectStream(params), variables)
        mutate(variables, {
            onSuccess: () => {
                episodeNotFoundCard.endStart(startId)
            },
            onError: () => {
                episodeNotFoundCard.endStart(startId)
                setLoadingState(null)
                setIsLoaded(false)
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

export function useTorrentStreamListener() {
    const serverStatus = useServerStatus()
    const { currentPlaylist, nextPlaylistEpisode } = usePlaylistManager()
    const { torrentstreamAutoplayInfo, autoplayNextTorrentstreamEpisode } = useTorrentstreamAutoplay()
    const { autoPlayTorrent } = useAutoPlaySelectedTorrent()
    const { handleStreamSelection, handleAutoSelectStream } = useHandleStartTorrentStream()
    const torrentStream_autoSelectFile = useAtomValue(__torrentStream_autoSelectFileAtom)

    const torrentStream_currentSessionAutoSelect = serverStatus?.torrentstreamSettings?.autoSelect

    useWebsocketMessageListener({
        type: WSEvents.TORRENTSTREAM_STATE,
        onMessage: ({ state }: { state: TorrentStreamEvents }) => {
            switch (state) {
                case TorrentStreamEvents.PreloadNextStream:
                    if (currentPlaylist && nextPlaylistEpisode) {
                        const episode = nextPlaylistEpisode.episode
                        if (!episode) return
                        if (torrentStream_currentSessionAutoSelect) {
                            logger("TORRENT STREAM LISTENER").info("Auto select is enabled, preparing next stream with auto select")
                            handleAutoSelectStream({
                                mediaId: episode.baseAnime?.id!,
                                episodeNumber: episode.episodeNumber!,
                                aniDBEpisode: episode.aniDBEpisode!,
                                preload: true,
                            })
                            return
                        } else if (
                            autoPlayTorrent?.torrent?.isBatch &&
                            torrentStream_autoSelectFile &&
                            autoPlayTorrent.entry.mediaId === episode.baseAnime?.id
                        ) {
                            logger("TORRENT STREAM LISTENER")
                                .info("Previous selection matches, preparing next stream by auto-selecting file for torrent stream")
                            const batchParams = getBatchSelectionParams(autoPlayTorrent.batchFiles, episode.episodeNumber!, episode.aniDBEpisode!)
                            handleStreamSelection({
                                mediaId: episode.baseAnime?.id!,
                                episodeNumber: episode.episodeNumber!,
                                aniDBEpisode: episode.aniDBEpisode!,
                                torrent: autoPlayTorrent.torrent,
                                chosenFileIndex: batchParams.fileIndex,
                                batchEpisodeFiles: batchParams.batchEpisodeFiles,
                                preload: true,
                            })
                            return
                        }
                    } else if (torrentstreamAutoplayInfo) {
                        logger("TORRENT STREAM LISTENER").info("Preparing next stream for episode", torrentstreamAutoplayInfo)
                        autoplayNextTorrentstreamEpisode(true)
                    }
                    break
            }
        },
    })
}
