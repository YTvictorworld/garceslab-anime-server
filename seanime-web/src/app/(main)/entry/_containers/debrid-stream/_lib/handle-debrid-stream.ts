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
import { chooseDebridStreamPlaybackType, streamsUseBuiltInPlayer } from "@/app/(main)/entry/_lib/stream-playback-type"
import { browserStartOptions } from "@/app/(main)/_features/native-player/client-profile-env"
import { type ProfileCodec, withoutCodec } from "@/app/(main)/_features/native-player/client-profile"
import { singleFlight } from "@/app/(main)/_features/native-player/single-flight"
import { restartRequest } from "@/app/(main)/_features/native-player/stream-restart"
import { episodeNotFoundCard } from "@/app/(main)/_features/stream-start/episode-not-found"
import { nativePlayer_openExternallyAtom, nativePlayer_restartStreamAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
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
    // in a browser, "Play in the browser" lets the server choose how it plays here ("browser",
    // with the browser's capability profile and quality, #100).
    const getPlaybackType = React.useCallback((forcePlaybackMethod?: ForcePlaybackMethod) => {
        return chooseDebridStreamPlaybackType({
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
        if (__isElectronDesktop__ || (variables.playbackType !== "nativeplayer" && variables.playbackType !== "browser") || !externalPlayerLink?.length) {
            setOpenExternally(null)
            return
        }
        const { preload: _preload, clientProfile: _profile, quality: _quality, qualityByNetwork: _picks, reuseRelease: _reuse, ...rest } = variables as typeof variables & { preload?: boolean }
        setOpenExternally({ run: () => mutate({ ...rest, playbackType: "externalPlayerLink" } as typeof variables) })
    }

    // A "browser" start carries what this browser plays and the quality chosen last (#100). Reading
    // the browser's capabilities can't fail the start: without them the server assumes little.
    const setRestart = useSetAtom(nativePlayer_restartStreamAtom)
    // `retry` (a start the person asked for, not a restart) lets the episode not found card open for
    // it until its answer; "Try again" runs it again.
    const sendStart = async (variables: Parameters<typeof mutate>[0], options: Parameters<typeof mutate>[1], retry?: () => void) => {
        // The browser's player can start this episode again with another audio track or a profile
        // without a codec it failed on (#100, §9.3 and §8.5). The profile is read again then.
        if (variables.playbackType === "browser" && !(variables as { preload?: boolean }).preload) {
            setRestart({
                mediaId: variables.mediaId,
                episodeNumber: variables.episodeNumber,
                // The same release and file (reuseRelease): an auto-selected episode isn't searched
                // again, which could pick another release whose tracks differ.
                run: changes => startStream(restartRequest(variables, changes) as typeof variables, {}),
            })
        } else if (!(variables as { preload?: boolean }).preload) {
            setRestart(null)
        }
        // Codecs the browser failed on, taken out of the profile for this start only (#100, §8.5).
        const { withoutCodecs, ...asked } = variables as typeof variables & { withoutCodecs?: ProfileCodec[] }
        let sent = asked as typeof variables
        if (variables.playbackType === "browser") {
            try {
                const options = await browserStartOptions()
                for (const c of withoutCodecs ?? []) options.clientProfile = withoutCodec(options.clientProfile, c)
                sent = { ...asked, ...options } as typeof variables
            }
            catch (err) {
                logger("DEBRID STREAM SELECTION").warning("Couldn't read this browser's capabilities", err)
            }
        }
        rememberOpenExternally(sent)
        // Garceslab Anime: registered with the object actually sent (the one with the browser's
        // profile), so its HTTP error and the mutation's own onSettled find this start.
        const startId = retry ? episodeNotFoundCard.beginStart(retry, sent) : null
        await new Promise<void>(resolve => {
            mutate(sent, {
                ...options,
                onSuccess: (...args) => {
                    episodeNotFoundCard.endStart(startId)
                    options?.onSuccess?.(...args)
                },
                onError: (...args) => {
                    episodeNotFoundCard.endStart(startId)
                    options?.onError?.(...args)
                },
                onSettled: (...args) => {
                    options?.onSettled?.(...args)
                    resolve()
                },
            })
        })
    }

    // One start at a time: reading the browser's capabilities takes a moment before the request
    // goes out, so a double click would otherwise send two starts.
    const startFlight = React.useRef(singleFlight())
    const startStream = (variables: Parameters<typeof mutate>[0], options: Parameters<typeof mutate>[1], retry?: () => void) =>
        startFlight.current.run(() => sendStart(variables, options, retry))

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
        void startStream(variables, {
            onSuccess: () => {
            },
            onError: () => {
                setState(null)
            },
        }, () => handleStreamSelection(params))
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
        void startStream(variables, {
            onSuccess: () => {
            },
            onError: () => {
                setState(null)
                React.startTransition(() => {
                    setCurrentSessionAutoSelect(false)
                })
            },
        }, () => handleAutoSelectStream(params))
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
