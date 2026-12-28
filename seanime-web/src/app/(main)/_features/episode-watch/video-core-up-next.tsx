import { useEpisodeTag } from "@/api/hooks/episode_tags.hooks"
import { EpisodeTagPill } from "@/app/(main)/_features/anime/_components/episode-tag-pill"
import { useNakamaWatchParty } from "@/app/(main)/_features/nakama/nakama-manager"
import { vc_currentTime, vc_duration, vc_ended, vc_miniPlayer, vc_paused } from "@/app/(main)/_features/video-core/video-core-atoms"
import { vc_pip } from "@/app/(main)/_features/video-core/video-core-pip"
import { useVideoCorePlaylist } from "@/app/(main)/_features/video-core/video-core-playlist"
import { vc_autoNextAtom } from "@/app/(main)/_features/video-core/video-core.atoms"
import { Button } from "@/components/ui/button"
import { getImageUrl } from "@/lib/server/assets"
import { useAtomValue } from "jotai"
import React from "react"
import { describeEpisodeSkip, upNextAiringNote } from "./next-episode"
import { upNextAllowed, upNextCountdownSeconds, upNextStage } from "./up-next"
import { type CountdownState, createUpNextCountdown } from "./up-next-countdown"
import { vc_episodeWatch } from "./use-video-core-episode-watch"

/**
 * Garceslab Anime: the web player's "Up next" card (docs/features/web-episode-watching.md),
 * Netflix-style, in the corner while the episode still plays: at the ending
 * credits, or in the last 90 s without them. Its countdown (15 s, or 10 s
 * when it comes back at the end after "Watch credits") plays the next
 * episode, so auto next still works; "Cancel" at the end stops it for this
 * episode. For a show still airing whose next episode isn't out yet, a note
 * says when it airs instead. Outside a global playlist the card takes care
 * of the end of the episode: the player doesn't jump to the next one itself.
 */
export function VideoCoreUpNext() {
    const watch = useAtomValue(vc_episodeWatch)
    const { playlistState, playEpisode, isGlobalPlaylistActive } = useVideoCorePlaylist()
    const { isParticipant: isWatchPartyParticipant } = useNakamaWatchParty()
    const autoNext = useAtomValue(vc_autoNextAtom)
    const currentTime = useAtomValue(vc_currentTime)
    const duration = useAtomValue(vc_duration)
    const paused = useAtomValue(vc_paused)
    const ended = useAtomValue(vc_ended)
    const isPiPActive = useAtomValue(vc_pip)
    const isMiniPlayer = useAtomValue(vc_miniPlayer)

    const playbackId = watch?.playbackId ?? null
    const nextEpisode = playlistState?.nextEpisode ?? null
    const nextTag = useEpisodeTag(nextEpisode?.type === "main" ? playlistState?.animeEntry?.mediaId : null, nextEpisode?.episodeNumber)
    const canAutoAdvance = !!nextEpisode && !isGlobalPlaylistActive && !isWatchPartyParticipant

    const triggeredRef = React.useRef<string | null>(null)
    /** `${playbackId}:early` after "Watch credits" (back at the end), `${playbackId}:end` for good. */
    const dismissedRef = React.useRef<string | null>(null)

    const [timer] = React.useState(createUpNextCountdown)
    const [countdown, setCountdown] = React.useState<CountdownState | null>(null)
    const playNextRef = React.useRef(() => {})
    playNextRef.current = () => playEpisode("next")
    const playbackIdRef = React.useRef(playbackId)
    playbackIdRef.current = playbackId

    React.useEffect(() => {
        timer.setOnChange(setCountdown)
        timer.setOnDone(() => {
            const current = playbackIdRef.current
            if (!current || triggeredRef.current === current) return
            triggeredRef.current = current
            playNextRef.current()
        })
        return () => {
            timer.setOnChange(() => {})
            timer.stop()
        }
    }, [timer])

    // A new episode: a new card.
    React.useEffect(() => {
        timer.stop()
        triggeredRef.current = null
        dismissedRef.current = null
    }, [playbackId, timer])

    const stage = upNextStage({
        currentTime,
        duration,
        ended,
        outroStart: watch?.endingStart,
        openingEnd: watch?.openingEnd,
        dismissedEarly: !!playbackId && dismissedRef.current === `${playbackId}:early`,
    })
    const allowed = !!playbackId && upNextAllowed({
        autoNextEnabled: autoNext,
        canAutoAdvance,
        paused,
        ended,
        isPiPActive,
        triggered: triggeredRef.current === playbackId,
        dismissedForGood: dismissedRef.current === `${playbackId}:end`,
    })

    React.useEffect(() => {
        if (!allowed || !stage) {
            timer.stop()
            return
        }
        // A countdown already running keeps going (also once the episode ends).
        timer.start(upNextCountdownSeconds(stage))
    }, [allowed, stage, timer])

    const airing = playlistState?.nextEpisodeAiring
    const noteShown = !!airing && !nextEpisode && autoNext && !isPiPActive && (!paused || ended)
        && upNextStage({ currentTime, duration, ended, outroStart: watch?.endingStart, openingEnd: watch?.openingEnd }) !== null

    if (isMiniPlayer) return null

    if (countdown && nextEpisode) {
        const skip = playlistState?.nextEpisodeSkip
        const title = nextEpisode.episodeTitle && nextEpisode.episodeTitle !== nextEpisode.displayTitle
            ? `${nextEpisode.displayTitle} · ${nextEpisode.episodeTitle}`
            : nextEpisode.displayTitle
        const image = nextEpisode.episodeMetadata?.image || nextEpisode.baseAnime?.bannerImage || nextEpisode.baseAnime?.coverImage?.large
        const done = countdown.total > 0 ? 1 - countdown.remaining / countdown.total : 0
        return (
            <div
                data-vc-element="up-next-card"
                className="absolute right-4 bottom-24 z-[70] w-[min(30rem,calc(100%-2rem))] rounded-xl border border-white/10 bg-gray-950/95 p-4 shadow-lg"
                onClick={e => e.stopPropagation()}
                onPointerMove={e => e.stopPropagation()}
            >
                <div className="flex gap-3 items-start">
                    <div className="w-28 aspect-video flex-none rounded-md overflow-hidden bg-white/5">
                        {image && <img src={getImageUrl(image)} alt="" className="w-full h-full object-cover" />}
                    </div>
                    <div className="min-w-0 flex-1">
                        <p className="text-xs font-semibold uppercase tracking-wide text-[--muted]">Next episode</p>
                        <p className="text-base font-semibold text-white line-clamp-2">{title}</p>
                        {nextTag && <EpisodeTagPill kind={nextTag} className="mt-1" />}
                    </div>
                </div>
                {skip && <p className="mt-2 text-sm text-[--muted]">{describeEpisodeSkip(skip)}</p>}
                <div className="mt-3 flex flex-wrap gap-2">
                    <Button
                        size="sm"
                        intent="primary"
                        className="relative overflow-hidden"
                        aria-label={`Next episode, playing in ${countdown.remaining} seconds`}
                        onClick={() => {
                            if (!playbackId) return
                            triggeredRef.current = playbackId
                            timer.stop()
                            playEpisode("next")
                        }}
                    >
                        <span
                            aria-hidden
                            className="absolute inset-y-0 left-0 bg-white/20 transition-[width] duration-1000 ease-linear"
                            style={{ width: `${Math.round(done * 100)}%` }}
                        />
                        <span className="relative">Next episode ({countdown.remaining})</span>
                    </Button>
                    <Button
                        size="sm"
                        intent="gray-subtle"
                        onClick={() => {
                            if (playbackId) dismissedRef.current = `${playbackId}:${ended ? "end" : "early"}`
                            timer.stop()
                        }}
                    >{ended ? "Cancel" : "Watch credits"}</Button>
                </div>
            </div>
        )
    }

    if (noteShown && airing) {
        return (
            <div
                data-vc-element="up-next-airing-note"
                className="absolute right-4 bottom-24 z-[70] max-w-[calc(100%-2rem)] rounded-xl border border-white/10 bg-gray-950/90 px-4 py-3 text-sm text-white shadow-lg"
            >
                {upNextAiringNote(airing)}
            </div>
        )
    }

    return null
}
