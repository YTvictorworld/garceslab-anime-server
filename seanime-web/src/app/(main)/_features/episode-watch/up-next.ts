import { getChapterType } from "../media-core/media-core-chapters"

/**
 * Garceslab Anime: when the web player shows its "Up next" card (the same
 * rules as the TV app). The card comes up while the episode still plays:
 * - when the ending starts (the ED from the chapters or AniSkip), when it
 *   sits near the end of the episode;
 * - without one, in the last 90 seconds (an episode's last minute and a half
 *   is its credits and preview);
 * - at the latest in the last 20 seconds (an ED that ends early);
 * - never in the first half, and never during the opening.
 * Its countdown plays the next episode. "Watch credits" hides it until the
 * episode ends, when it comes back once more. Pure, so tests load it.
 */

/** The card shows this long before the end at the latest. */
export const UP_NEXT_LEAD_SECONDS = 20
/** Without skip data or chapters, the card shows this long before the end. */
export const UP_NEXT_FALLBACK_LEAD_SECONDS = 90
/** Countdown when the card comes up before the end. */
export const UP_NEXT_COUNTDOWN_SECONDS = 15
/** Countdown when it comes up at the end (after "Watch credits"). */
export const UP_NEXT_END_COUNTDOWN_SECONDS = 10
/** An ED that starts earlier than this before the end isn't "the end" (a long part after the credits). */
export const UP_NEXT_MAX_OUTRO_LEAD_SECONDS = 180
/** The card never comes up in the first half (short files, bad durations). */
const MIN_PROGRESS = 0.5
/** At the end. */
const END_PROGRESS = 0.97

export type UpNextStage = "early" | "end"

function usableOutroStart(outroStart: number | null | undefined, duration: number): outroStart is number {
    return outroStart != null
        && Number.isFinite(outroStart)
        && outroStart >= duration * MIN_PROGRESS
        && outroStart < duration
        && duration - outroStart <= UP_NEXT_MAX_OUTRO_LEAD_SECONDS
}

export function upNextStage(options: {
    currentTime: number
    duration: number
    ended: boolean
    /** Where the ending starts, in seconds; null without skip data or chapters. */
    outroStart?: number | null
    /** Where the opening ends, in seconds, when known: no card before it. */
    openingEnd?: number | null
    /** "Watch credits" was chosen: nothing until the end. */
    dismissedEarly?: boolean
}): UpNextStage | null {
    const { currentTime, duration, ended, outroStart, openingEnd, dismissedEarly } = options
    if (!(duration > 0) || !Number.isFinite(duration)) return null
    const progress = currentTime / duration
    if (ended && progress >= END_PROGRESS) return "end"
    if (dismissedEarly || !(currentTime > 0) || progress < MIN_PROGRESS) return null
    if (openingEnd != null && Number.isFinite(openingEnd) && currentTime < openingEnd) return null

    const remaining = duration - currentTime
    if (remaining <= UP_NEXT_LEAD_SECONDS) return "early"
    if (usableOutroStart(outroStart, duration)) return currentTime >= outroStart ? "early" : null
    return remaining <= UP_NEXT_FALLBACK_LEAD_SECONDS ? "early" : null
}

export function upNextCountdownSeconds(stage: UpNextStage): number {
    return stage === "early" ? UP_NEXT_COUNTDOWN_SECONDS : UP_NEXT_END_COUNTDOWN_SECONDS
}

/**
 * Whether the card may run at all, whatever the time: auto next on, a next
 * episode that can be played, not paused by the user (an ended video reports
 * paused), no picture in picture, and not already played or cancelled for
 * good for this episode.
 */
export function upNextAllowed(options: {
    autoNextEnabled: boolean
    canAutoAdvance: boolean
    paused: boolean
    ended: boolean
    isPiPActive: boolean
    /** The countdown already played the next episode. */
    triggered: boolean
    /** Cancelled at the end: not again for this episode. */
    dismissedForGood: boolean
}): boolean {
    const { autoNextEnabled, canAutoAdvance, paused, ended, isPiPActive, triggered, dismissedForGood } = options
    if (!autoNextEnabled || !canAutoAdvance || isPiPActive) return false
    if (paused && !ended) return false
    return !triggered && !dismissedForGood
}

type ChapterCue = { startTime: number, endTime: number, text: string }
type SkipInterval = { interval?: { startTime: number, endTime?: number } | null } | null | undefined

/**
 * Where the episode's ending credits start, in seconds, or null: the file's
 * Ending / ED / Outro / Credits chapter in the second half of the episode,
 * else AniSkip's ED. The completion point and the Up next card both use it.
 */
export function episodeEndingStart(chapters: readonly ChapterCue[] | null | undefined, aniSkipEnding: SkipInterval, duration: number): number | null {
    if (duration > 0) {
        for (const chapter of chapters ?? []) {
            const type = getChapterType(chapter.text)
            if ((type === "Ending" || type === "Outro") && chapter.startTime >= duration * MIN_PROGRESS && chapter.startTime < duration) {
                return chapter.startTime
            }
        }
    }
    const start = aniSkipEnding?.interval?.startTime
    return start != null && Number.isFinite(start) && start > 0 ? start : null
}

/** Where the opening ends, in seconds, or null: the Opening chapter, else AniSkip's OP. */
export function episodeOpeningEnd(chapters: readonly ChapterCue[] | null | undefined, aniSkipOpening: SkipInterval): number | null {
    for (const chapter of chapters ?? []) {
        if (getChapterType(chapter.text) === "Opening" && chapter.endTime > 0) return chapter.endTime
    }
    const end = aniSkipOpening?.interval?.endTime
    return end != null && Number.isFinite(end) && end > 0 ? end : null
}
