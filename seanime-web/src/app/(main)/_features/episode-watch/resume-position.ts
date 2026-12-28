/**
 * Garceslab Anime: where each episode was left, for the web player and the
 * episode cards (docs/features/web-episode-watching.md). The server keeps one
 * position per episode (GET /api/v1/continuity/episodes/{mediaId}); the watch
 * history keeps only the last episode opened of a show, so it is only the
 * fallback for an episode without its own row (a position saved before the
 * server kept one per episode). The same rules as the TV app. Pure.
 */

/** The fields of the server's Continuity_WatchHistoryItem that resuming reads. */
export type WatchHistoryItem = {
    mediaId: number
    episodeNumber: number
    currentTime: number
    duration: number
}

/** The watch history by media id (the server's Continuity_WatchHistory). */
export type WatchHistory = Record<number, WatchHistoryItem | undefined>

/** One episode's saved position (the server's Continuity_EpisodeProgress). */
export type EpisodeProgress = {
    episodeNumber: number
    positionSec: number
    /** Seconds; 0 when the player didn't know it. */
    duration: number
    /** Watched to 90 % once; stays true when the episode is watched again. */
    completed: boolean
    /** Unix seconds. */
    updatedAt: number
}

/** A show's per-episode positions, or nothing (not loaded yet, continuity off). */
export type EpisodePositions = readonly EpisodeProgress[] | null | undefined

/** From this far into an episode it counts as watched: no progress bar, it plays from the start. */
export const WATCHED_RATIO = 0.9
/** The player resumes from 10 s in (earlier: from the start), up to 90 %. */
export const RESUME_MIN_SECONDS = 10
/** A rewatch of a completed episode left in this window resumes instead of counting as watched. */
export const REWATCH_RESUME_MIN_SECONDS = 10
export const REWATCH_RESUME_MIN_RATIO = 0.02
/** Episode cards show the bar from 5 % to 90 %. */
export const CARD_MIN_PERCENT = 5
export const CARD_MAX_PERCENT = 90

/** The episode's saved position, and whether it counts as watched. */
export type SavedEpisodePosition = { positionSec: number, duration: number, watched: boolean }

function reachedWatched(positionSec: number, duration: number): boolean {
    return duration > 0 && positionSec / duration >= WATCHED_RATIO
}

/** A completed episode's position that a rewatch resumes from (not at or near 0, under 90 %). */
function inRewatchWindow(positionSec: number, duration: number): boolean {
    if (!(duration > 0)) return false
    const ratio = positionSec / duration
    return positionSec >= REWATCH_RESUME_MIN_SECONDS && ratio >= REWATCH_RESUME_MIN_RATIO && ratio < WATCHED_RATIO
}

/**
 * Where an episode was left: its own row when the server has one, otherwise
 * the show's watch history when that is for this episode. null when nothing
 * was saved for it. A row saved without the episode's length borrows it from
 * the watch history of the same episode.
 *
 * Watched: left at 90 % or more, or `completed` and left at or near the start
 * (a completed episode watched again and left halfway resumes there).
 */
export function getSavedEpisodePosition(
    watchHistory: WatchHistory | null | undefined,
    source: { mediaId: number, episodeNumber: number },
    episodes?: EpisodePositions,
): SavedEpisodePosition | null {
    const row = episodes?.find(item => item.episodeNumber === source.episodeNumber)
    const item = watchHistory?.[source.mediaId]
    const historyForEpisode = item && item.episodeNumber === source.episodeNumber ? item : null
    if (row) {
        const duration = row.duration > 0 ? row.duration : (historyForEpisode && historyForEpisode.duration > 0 ? historyForEpisode.duration : row.duration)
        return {
            positionSec: row.positionSec,
            duration,
            watched: reachedWatched(row.positionSec, duration) || (row.completed && !inRewatchWindow(row.positionSec, duration)),
        }
    }
    if (!historyForEpisode) return null
    const { currentTime, duration } = historyForEpisode
    return { positionSec: currentTime, duration, watched: reachedWatched(currentTime, duration) }
}

/**
 * Where the player resumes the episode, in seconds, or 0 to start from the
 * beginning: the saved position when it is from 10 s in up to 90 %, the
 * episode isn't watched, and it lies inside the file being played
 * (`playerDuration`, when known).
 */
export function getEpisodeResumePosition(
    watchHistory: WatchHistory | null | undefined,
    source: { mediaId: number, episodeNumber: number },
    episodes?: EpisodePositions,
    playerDuration?: number | null,
): number {
    const saved = getSavedEpisodePosition(watchHistory, source, episodes)
    if (!saved || saved.watched || !(saved.duration > 0)) return 0
    if (saved.positionSec < RESUME_MIN_SECONDS || saved.positionSec / saved.duration >= WATCHED_RATIO) return 0
    if (playerDuration && playerDuration > 0 && saved.positionSec >= playerDuration) return 0
    return saved.positionSec
}

/** An episode card's progress bar, in percent: hidden (0) under 5 %, over 90 % and for a watched episode. */
export function getSavedEpisodePercent(
    watchHistory: WatchHistory | null | undefined,
    source: { mediaId: number, episodeNumber: number },
    episodes?: EpisodePositions,
): number {
    const saved = getSavedEpisodePosition(watchHistory, source, episodes)
    if (!saved || saved.watched || !saved.positionSec || !(saved.duration > 0)) return 0
    const percent = Math.round((saved.positionSec / saved.duration) * 100)
    if (percent > CARD_MAX_PERCENT || percent < CARD_MIN_PERCENT) return 0
    return percent
}

/** Whole minutes left from the saved position to the end, or 0 when the card shows no bar. */
export function getSavedEpisodeMinutesLeft(
    watchHistory: WatchHistory | null | undefined,
    source: { mediaId: number, episodeNumber: number },
    episodes?: EpisodePositions,
): number {
    if (!getSavedEpisodePercent(watchHistory, source, episodes)) return 0
    const saved = getSavedEpisodePosition(watchHistory, source, episodes)!
    return Math.round((saved.duration - saved.positionSec) / 60)
}

/** How long the player waits for an episode's own positions before resuming from the watch history alone. */
export const EPISODE_POSITIONS_WAIT_MS = 1500

/**
 * Milliseconds the resume decision still waits for the episode's own
 * positions: 0 to decide now (they arrived, aren't being asked for, or the
 * wait is over: the watch history alone decides then).
 */
export function episodePositionsWaitMs(loading: boolean, waitedMs: number, maxMs = EPISODE_POSITIONS_WAIT_MS): number {
    if (!loading) return 0
    return Math.max(0, maxMs - Math.max(0, waitedMs))
}
