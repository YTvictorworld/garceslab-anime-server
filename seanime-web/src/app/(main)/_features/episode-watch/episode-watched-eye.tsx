import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { Anime_Entry } from "@/api/generated/types"
import { useUpdateAnimeEntryProgress } from "@/api/hooks/anime_entries.hooks"
import { IconButton } from "@/components/ui/button"
import { cn } from "@/components/ui/core/styling"
import { Tooltip } from "@/components/ui/tooltip"
import { useQueryClient } from "@tanstack/react-query"
import React from "react"
import { LuEye, LuEyeOff } from "react-icons/lu"
import { toast } from "sonner"
import { cancelQueuedSavesAfter } from "./completion-save"
import { episodeHasEye, watchedEyeToggle } from "./mark-watched"

/**
 * Garceslab Anime: saves an anime's list progress for the current profile
 * (the eye on episode rows and in the player). The anime page shows it at
 * once (its eyes and progress read the entry), and the server's answer
 * refetches it. `note` is a toast for a change that covers more than one
 * episode. Resolves false when the save failed (the server's error is shown
 * and the entry refetched), so the player's eye can roll back.
 */
export function useSaveEpisodeProgress(mediaId: number | null | undefined) {
    const qc = useQueryClient()
    const { mutateAsync } = useUpdateAnimeEntryProgress(mediaId, 0, false)
    return React.useCallback(async (id: number, totalEpisodes: number | null | undefined, progress: number, note: string | null) => {
        const entryKey = [API_ENDPOINTS.ANIME_ENTRIES.GetAnimeEntry.key, String(id)]
        qc.setQueryData<Anime_Entry | undefined>(entryKey, current => current
            ? { ...current, listData: { ...(current.listData ?? {}), progress } as Anime_Entry["listData"] }
            : current)
        try {
            // Saves still queued for later episodes go first (dropped, or answered), so this one lands last.
            await cancelQueuedSavesAfter(id, progress)
            await mutateAsync({ mediaId: id, episodeNumber: progress, totalEpisodes: totalEpisodes || 0 })
            if (note) toast.info(note)
            return true
        }
        catch {
            await qc.invalidateQueries({ queryKey: entryKey })
            return false
        }
    }, [mutateAsync, qc])
}

type EpisodeWatchedEyeProps = {
    mediaId: number
    /** The episode's number in the list progress (progressNumber). */
    episodeNumber: number
    /** Anime_Episode.type: only main episodes get the eye. */
    episodeType?: string | null
    /** The profile's list progress for the anime. */
    progress: number | null | undefined
    totalEpisodes?: number | null
    className?: string
}

/**
 * Garceslab Anime: the eye on an episode row (docs/features/web-episode-watching.md).
 * It always shows the state: an open eye = watched (the list progress is at
 * or past the episode), a slashed, dimmed eye = not watched. A click marks it
 * watched (progress = N) or unwatched (progress = N - 1), without asking.
 */
export function EpisodeWatchedEye({ mediaId, episodeNumber, episodeType, progress, totalEpisodes, className }: EpisodeWatchedEyeProps) {
    const save = useSaveEpisodeProgress(mediaId)
    const [saving, setSaving] = React.useState(false)
    if (!episodeHasEye({ mediaId, progressNumber: episodeNumber, type: episodeType })) return null
    const toggle = watchedEyeToggle(episodeNumber, progress)

    return (
        <Tooltip
            trigger={<IconButton
                data-episode-watched-eye={toggle.watched ? "watched" : "unwatched"}
                aria-label={toggle.label}
                aria-pressed={toggle.watched}
                icon={toggle.watched ? <LuEye /> : <LuEyeOff />}
                intent={toggle.watched ? "primary-subtle" : "gray-basic"}
                size="xs"
                className={cn(!toggle.watched && "opacity-60 hover:opacity-100", className)}
                disabled={saving}
                onClick={e => {
                    e.stopPropagation()
                    setSaving(true)
                    void save(mediaId, totalEpisodes, toggle.nextProgress, toggle.toast).finally(() => setSaving(false))
                }}
            />}
        >{toggle.watched ? "Mark as unwatched" : "Mark as watched"}</Tooltip>
    )
}
