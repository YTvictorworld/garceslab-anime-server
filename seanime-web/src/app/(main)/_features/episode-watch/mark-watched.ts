/**
 * Garceslab Anime: when an episode counts as watched in the web player, and
 * the explicit "mark as watched" actions (docs/features/web-episode-watching.md).
 * The same rules as the TV app: an episode is watched once playback reaches
 * the start of its ending credits or 85 %, whichever comes first; leaving
 * earlier never marks it. Marking an episode watched saves list progress N,
 * unmarking saves N - 1 (list progress is a count). Pure, so tests load it.
 */

/** Playback past this counts as watched by itself, unless the credits started earlier. */
export const AUTO_COMPLETION_RATIO = 0.85
/**
 * An "ending" (ED from AniSkip or the chapters) that starts before this share
 * of the runtime is not trusted as the credits: a recap or eyecatch chapter,
 * or AniSkip times for another cut of the episode. Then 85 % alone applies.
 */
export const ENDING_MIN_RATIO = 0.70

/** "Next episode" asks first only while more than this is left (seconds and share of the runtime). */
export const NEXT_EPISODE_ASK_MIN_SECONDS_LEFT = 90
export const NEXT_EPISODE_ASK_MIN_RATIO_LEFT = 0.08

/** Whether the profile's list already counts the episode as watched. */
export function isEpisodeWatched(progress: number | null | undefined, episodeNumber: number): boolean {
    return episodeNumber > 0 && (progress ?? 0) >= episodeNumber
}

/** The list progress after "Mark as watched" (earlier episodes count too). */
export function progressAfterMarkWatched(episodeNumber: number): number {
    return Math.max(0, Math.floor(episodeNumber))
}

/** The list progress after "Mark as unwatched": the episodes before it stay watched. */
export function progressAfterMarkUnwatched(episodeNumber: number): number {
    return Math.max(0, Math.floor(episodeNumber) - 1)
}

/** The ending's start when it can be trusted as the credits (last 30 % of the runtime), else null. */
export function trustedEndingStart(duration: number, endingStart: number | null | undefined): number | null {
    if (!(duration > 0) || endingStart == null || !Number.isFinite(endingStart)) return null
    if (endingStart < duration * ENDING_MIN_RATIO || endingStart >= duration) return null
    return endingStart
}

/** Which point marks the episode watched, and where: the credits when they start before 85 %. */
export function completionReason(duration: number, endingStart: number | null | undefined): { kind: "credits" | "85%", at: number } {
    const fallback = duration * AUTO_COMPLETION_RATIO
    const credits = trustedEndingStart(duration, endingStart)
    return credits != null && credits < fallback ? { kind: "credits", at: credits } : { kind: "85%", at: fallback }
}

/**
 * Where an episode counts as watched by itself, in seconds: the start of its
 * ending credits (not the file's end: some shows have a preview after them)
 * or 85 % of the runtime, whichever comes first.
 */
export function completionPoint(duration: number, endingStart: number | null | undefined): number {
    return completionReason(duration, endingStart).at
}

/** Whether playback has reached the completion point. */
export function hasReachedCompletion(currentTime: number, duration: number, endingStart: number | null | undefined): boolean {
    if (!(duration > 0) || !Number.isFinite(duration) || !Number.isFinite(currentTime)) return false
    return currentTime >= completionPoint(duration, endingStart)
}

/** The log line for the automatic save: which point fired. */
export function completionLogReason(currentTime: number, duration: number, endingStart: number | null | undefined): string {
    const reason = completionReason(duration, endingStart)
    return reason.kind === "credits"
        ? `credits reached at ${Math.round(currentTime)} s (${Math.round(currentTime / duration * 100)}%)`
        : `85% reached at ${Math.round(currentTime)} s`
}

/**
 * What the user chose for the playing episode with the player's eye (or the
 * "Mark as watched and continue" button): the automatic save respects it.
 */
export type UserWatchedChoice = "none" | "marked" | "unmarked"

/** The automatic "watched" save of the playing episode. */
export type CompletionMark = "idle" | "pending" | "saved" | "failed"

/**
 * Whether the automatic "watched" save goes now: once per episode, when
 * playback reaches the completion point, and never after the user marked or
 * unmarked the episode during this playback.
 */
export function autoCompletionDue(options: {
    currentTime: number
    duration: number
    endingStart: number | null | undefined
    alreadyRequested: boolean
    choice: UserWatchedChoice
}): boolean {
    if (options.alreadyRequested || options.choice !== "none") return false
    return hasReachedCompletion(options.currentTime, options.duration, options.endingStart)
}

/** The list progress the player's eye shows: the automatic save counts once it is under way, unless the user unmarked. */
export function playerEyeProgress(listProgress: number | null | undefined, episodeNumber: number, completion: CompletionMark, choice: UserWatchedChoice): number {
    const progress = Math.max(0, listProgress ?? 0)
    if ((completion === "pending" || completion === "saved") && choice !== "unmarked") {
        return Math.max(progress, episodeNumber)
    }
    return progress
}

/** The episode is watched or is being saved as watched: nothing to offer. */
export function isAlreadyMarked(state: { completion: CompletionMark, listProgress?: number | null, episodeNumber: number }): boolean {
    return state.completion === "saved" || state.completion === "pending" || isEpisodeWatched(state.listProgress, state.episodeNumber)
}

export type PlaybackMarkState = {
    currentTime: number
    duration: number
    /** The episode's ED start in seconds, null without skip data. */
    endingStart?: number | null
    completion: CompletionMark
    /** The list progress as the player shows it (the eye). */
    listProgress?: number | null
    episodeNumber: number
    /** A regular anime episode (has an AniList id and a main episode number). */
    markable: boolean
}

/** Whether pressing "Next episode" now is "before the end": more than 90 s and 8 % left. */
export function nextEpisodePressIsEarly(currentTime: number, duration: number): boolean {
    if (!(duration > 0) || !Number.isFinite(duration) || !Number.isFinite(currentTime)) return false
    const left = duration - currentTime
    return left > NEXT_EPISODE_ASK_MIN_SECONDS_LEFT && left > duration * NEXT_EPISODE_ASK_MIN_RATIO_LEFT
}

/**
 * "Next episode" before the end: offer "Mark as watched and continue" next to
 * "Continue without marking" when the episode isn't watched yet (before both
 * the credits and 85 %, no save under way, not watched in the list).
 */
export function offerMarkOnNextEpisode(state: PlaybackMarkState): boolean {
    if (!state.markable || !(state.duration > 0) || isAlreadyMarked(state)) return false
    if (!nextEpisodePressIsEarly(state.currentTime, state.duration)) return false
    return !hasReachedCompletion(state.currentTime, state.duration, state.endingStart)
}

export type WatchedEyeToggle = {
    /** The state the eye shows now. */
    watched: boolean
    /** The list progress a press saves. */
    nextProgress: number
    /** The button's label (tooltip and screen readers). */
    label: string
    /** A short note when the press changes more than this one episode, else null. */
    toast: string | null
}

/**
 * The eye on an episode: open eye = watched (progress >= N), slashed eye =
 * not watched. A press marks it watched (progress = N) or unwatched
 * (progress = N - 1). List progress is a count, so that can change other
 * episodes too; then a toast says which.
 */
export function watchedEyeToggle(episodeNumber: number, progress: number | null | undefined): WatchedEyeToggle {
    const current = Math.max(0, progress ?? 0)
    if (isEpisodeWatched(current, episodeNumber)) {
        const nextProgress = progressAfterMarkUnwatched(episodeNumber)
        return {
            watched: true,
            nextProgress,
            label: `Mark episode ${episodeNumber} as unwatched`,
            toast: current > episodeNumber
                ? `Episode ${episodeNumber} and later marked unwatched (progress ${nextProgress})`
                : null,
        }
    }
    const nextProgress = progressAfterMarkWatched(episodeNumber)
    const from = current + 1
    return {
        watched: false,
        nextProgress,
        label: `Mark episode ${episodeNumber} as watched`,
        toast: episodeNumber > from ? `Marked ${from}–${episodeNumber} as watched` : null,
    }
}

/**
 * Whether an episode gets the eye: a main episode (not a special or NC) of an
 * anime with an AniList id, with a list progress number.
 */
export function episodeHasEye(options: { mediaId: number | null | undefined, progressNumber: number | null | undefined, type?: string | null }): boolean {
    if (!options.mediaId || options.mediaId <= 0 || !options.progressNumber || options.progressNumber <= 0) return false
    return !options.type || options.type === "main"
}

/** How long after the "completed" report the server may still be writing the progress it saved. */
export const UNMARK_RACE_WINDOW_MS = 15_000
export const UNMARK_RESEND_DELAY_MS = 3_000

/** Whether an unmark now may land before the server's own save of the completion it just heard. */
export function unmarkMayBeOvertaken(completedReportedAt: number | null, now: number): boolean {
    return completedReportedAt !== null && now - completedReportedAt < UNMARK_RACE_WINDOW_MS
}

/**
 * When to send an unmark again (ms from now): 3 s later, and once more just
 * after the end of the 15 s window, when it may have been overtaken; none
 * otherwise.
 */
export function unmarkResendDelays(completedReportedAt: number | null, now: number): number[] {
    if (!unmarkMayBeOvertaken(completedReportedAt, now)) return []
    const windowEnd = completedReportedAt! + UNMARK_RACE_WINDOW_MS - now + 1_000
    return windowEnd > UNMARK_RESEND_DELAY_MS ? [UNMARK_RESEND_DELAY_MS, windowEnd] : [UNMARK_RESEND_DELAY_MS]
}

/**
 * Whether the delayed resend of an unmark still has something to fix: only
 * when the list shows the unmarked episode watched again (the server's own
 * save of the completion landed after the unmark). Progress past it (someone
 * moved it ahead, maybe on another device), or already at N - 1 or lower,
 * is left alone.
 */
export function unmarkResendNeeded(listProgress: number | null | undefined, episodeNumber: number): boolean {
    return listProgress === episodeNumber
}
