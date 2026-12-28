import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { useGetAnimeEntry } from "@/api/hooks/anime_entries.hooks"
import { MediaCoreControlButtonIcon } from "@/app/(main)/_features/media-core/media-core-control-bar"
import { vc_isMobile, vc_miniPlayer, vc_videoElement } from "@/app/(main)/_features/video-core/video-core-atoms"
import { Button } from "@/components/ui/button"
import { cn } from "@/components/ui/core/styling"
import { useQueryClient } from "@tanstack/react-query"
import { atom, useAtom, useAtomValue } from "jotai"
import React from "react"
import { LuEye, LuEyeOff } from "react-icons/lu"
import { resendUnmark } from "./completion-save"
import { useSaveEpisodeProgress } from "./episode-watched-eye"
import { offerMarkOnNextEpisode, playerEyeProgress, unmarkResendDelays, watchedEyeToggle } from "./mark-watched"
import { vc_episodeWatch } from "./use-video-core-episode-watch"

/**
 * Garceslab Anime: the player's eye and its "Mark as watched and continue"
 * card (docs/features/web-episode-watching.md).
 */

/** The eye's state: the list progress, plus the automatic save once under way (unless the user unmarked). */
function usePlayerEye() {
    const watch = useAtomValue(vc_episodeWatch)
    const { data: entry } = useGetAnimeEntry(watch?.markable ? watch.mediaId : null)
    const progress = watch ? playerEyeProgress(entry?.listData?.progress, watch.episodeNumber, watch.completion, watch.choice) : 0
    return { watch, progress }
}

/**
 * The eye in the player's controls, for episodes the list tracks: an open eye
 * = watched, a slashed eye = not watched. A click marks the playing episode
 * watched (progress N) or unwatched (progress N - 1). The automatic save
 * respects it: marked, the credits or 85 % don't save again; unmarked, they
 * don't mark it again during this playback.
 */
export function VideoCoreWatchedEyeButton() {
    const isMobile = useAtomValue(vc_isMobile)
    const isMiniPlayer = useAtomValue(vc_miniPlayer)
    const { watch, progress } = usePlayerEye()
    const save = useSaveEpisodeProgress(watch?.mediaId)
    const qc = useQueryClient()
    const [saving, setSaving] = React.useState(false)
    const latestWatch = React.useRef(watch)
    latestWatch.current = watch

    if (!watch?.markable || isMiniPlayer) return null
    const toggle = watchedEyeToggle(watch.episodeNumber, progress)

    async function handleClick() {
        if (!watch || saving) return
        const before = { choice: watch.choice, completion: watch.completion }
        setSaving(true)
        try {
            if (toggle.watched) {
                watch.actions.setChoice("unmarked")
                // The automatic save (queued, retrying or under way) goes first, so the lower progress reaches the server last.
                await watch.actions.cancelCompletion()
                const ok = await save(watch.mediaId, watch.totalEpisodes, toggle.nextProgress, toggle.toast)
                if (!ok) {
                    watch.actions.setChoice(before.choice)
                    if (before.completion === "pending" && before.choice !== "unmarked") watch.actions.requeueCompletion()
                } else {
                    // The server may still be saving the "completed" it just heard: send the unmark
                    // again after it (soon, and at the end of the window), unless the user marked it
                    // again or another episode plays by then.
                    const { playbackId, mediaId, totalEpisodes, episodeNumber } = watch
                    for (const delay of unmarkResendDelays(watch.actions.lastCompletedReportAt(), Date.now())) {
                        setTimeout(() => {
                            const now = latestWatch.current
                            if (now?.playbackId === playbackId && now.choice === "unmarked") {
                                void resendUnmark(mediaId, episodeNumber, totalEpisodes).then(sent => {
                                    if (sent) void qc.invalidateQueries({ queryKey: [API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.key, String(mediaId)] })
                                })
                            }
                        }, delay)
                    }
                }
            } else {
                watch.actions.setChoice("marked")
                const ok = await save(watch.mediaId, watch.totalEpisodes, toggle.nextProgress, toggle.toast)
                if (!ok) watch.actions.setChoice(before.choice)
            }
        }
        finally {
            setSaving(false)
        }
    }

    return (
        <span
            data-vc-element="watched-eye"
            data-vc-state={toggle.watched ? "watched" : "unwatched"}
            title={toggle.watched ? "Mark as unwatched" : "Mark as watched"}
            aria-label={toggle.label}
            className={cn("h-full flex items-center", !toggle.watched && "opacity-70")}
        >
            <MediaCoreControlButtonIcon
                icons={[["watched", LuEye], ["unwatched", LuEyeOff]]}
                state={toggle.watched ? "watched" : "unwatched"}
                iconClass={toggle.watched ? "text-[--brand]" : undefined}
                onClick={() => void handleClick()}
                isMobile={isMobile}
                isMiniPlayer={isMiniPlayer}
            />
        </span>
    )
}

type MarkWatchedPrompt = {
    episodeNumber: number
    nextLabel: string
    playNext: () => void
}

export const vc_markWatchedPrompt = atom<MarkWatchedPrompt | null>(null)

/**
 * "Next episode" pressed before the end (more than 90 s and 8 % left) of an
 * episode that isn't watched yet (before both its credits and 85 %, no save
 * under way, not watched in the list): the card asks first. Otherwise plays
 * the next episode at once.
 */
export function useRequestNextEpisode() {
    const { watch, progress } = usePlayerEye()
    const video = useAtomValue(vc_videoElement)
    const [, setPrompt] = useAtom(vc_markWatchedPrompt)
    return React.useCallback((playNext: () => void, nextLabel?: string | null) => {
        if (watch && video && offerMarkOnNextEpisode({
            currentTime: video.currentTime,
            duration: video.duration,
            endingStart: watch.endingStart,
            completion: watch.completion,
            listProgress: progress,
            episodeNumber: watch.episodeNumber,
            markable: watch.markable,
        })) {
            setPrompt({ episodeNumber: watch.episodeNumber, nextLabel: nextLabel || "the next episode", playNext })
            return
        }
        playNext()
    }, [watch, video, progress, setPrompt])
}

/** The card in the corner: "Mark as watched and continue", "Continue without marking" (focused), "Cancel". */
export function VideoCoreMarkWatchedPrompt() {
    const [prompt, setPrompt] = useAtom(vc_markWatchedPrompt)
    const watch = useAtomValue(vc_episodeWatch)
    const isMiniPlayer = useAtomValue(vc_miniPlayer)
    const secondaryRef = React.useRef<HTMLButtonElement>(null)

    // Another episode, or the player closed: the question is gone.
    const playbackId = watch?.playbackId
    React.useEffect(() => {
        setPrompt(null)
    }, [playbackId, setPrompt])

    React.useEffect(() => {
        if (prompt) secondaryRef.current?.focus()
    }, [prompt])

    if (!prompt || isMiniPlayer) return null

    const close = () => setPrompt(null)
    return (
        <div
            data-vc-element="mark-watched-prompt"
            role="dialog"
            aria-label="Mark as watched and continue?"
            className="absolute right-4 bottom-24 z-[70] w-[min(28rem,calc(100%-2rem))] rounded-xl border border-white/10 bg-gray-950/95 p-4 shadow-lg"
            onClick={e => e.stopPropagation()}
            onPointerMove={e => e.stopPropagation()}
            onKeyDown={e => {
                if (e.key === "Escape") {
                    e.stopPropagation()
                    close()
                }
            }}
        >
            <p className="text-base font-semibold text-white">Mark as watched and continue?</p>
            <p className="mt-1 text-sm text-[--muted]">
                Episode {prompt.episodeNumber} isn't marked as watched yet. Start {prompt.nextLabel} now?
            </p>
            <div className="mt-4 flex flex-wrap gap-2">
                <Button
                    size="sm"
                    intent="primary"
                    onClick={() => {
                        close()
                        watch?.actions.markCompleted()
                        prompt.playNext()
                    }}
                >Mark as watched and continue</Button>
                <Button
                    ref={secondaryRef}
                    size="sm"
                    intent="gray-subtle"
                    onClick={() => {
                        close()
                        prompt.playNext()
                    }}
                >Continue without marking</Button>
                <Button size="sm" intent="gray-basic" onClick={close}>Cancel</Button>
            </div>
        </div>
    )
}
