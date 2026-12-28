import type { EpisodeTags_Kind } from "@/api/generated/types"

/**
 * Garceslab Anime: which episode the web player plays next (the same rules as
 * the TV app). With "Skip filler and recaps" on, the next episode is the first
 * one after the current one that isn't filler or recap; MIX episodes are kept
 * (they carry canon story), and so are episodes the tags don't list. An
 * episode that hasn't aired yet is never offered: the player says when it
 * airs instead. Episode numbers here are list progress numbers. Pure.
 */

/** Episode (progress) number -> tag. */
export type NextEpisodeTags = ReadonlyMap<number, EpisodeTags_Kind>

/** What "Skip filler and recaps" jumps over. */
export function isSkippableEpisodeTag(kind: EpisodeTags_Kind | undefined): boolean {
    return kind === "filler" || kind === "recap"
}

export type NextEpisodeSkip = {
    /** First and last episode jumped over. */
    from: number
    to: number
    /** What was jumped over: only filler, only recaps, or both. */
    kinds: "filler" | "recap" | "both"
}

export type NextEpisodePlan = {
    /** The episode to play next. */
    episodeNumber: number
    skip: NextEpisodeSkip | null
}

/**
 * Where "next" goes. `natural` is the episode the player would play without
 * tags (null when there is none); the plan only differs from it when skipping
 * is on, tags are known, and there is a non-filler episode to land on:
 * - `lastEpisode`: the anime's episode count, when known; a jump past it falls
 *   back to the natural next episode (an anime that ends on filler).
 * - `available`: the episodes that can be played (files on disk); a jump to
 *   one that isn't there falls back as well.
 */
export function planNextEpisode(options: {
    current: number | null | undefined
    natural: number | null | undefined
    tags: NextEpisodeTags | null | undefined
    skipFiller: boolean
    lastEpisode?: number | null
    available?: ReadonlySet<number> | null
}): NextEpisodePlan | null {
    const { current, natural, tags, skipFiller, lastEpisode, available } = options
    if (!natural) return null
    const plain: NextEpisodePlan = { episodeNumber: natural, skip: null }
    if (!skipFiller || !tags || !current || natural !== current + 1) return plain

    let target = natural
    let filler = false
    let recap = false
    // The map is finite, so an untagged episode always ends the walk.
    while (isSkippableEpisodeTag(tags.get(target))) {
        if (tags.get(target) === "filler") filler = true
        else recap = true
        target++
    }
    if (target === natural) return plain
    if (lastEpisode && target > lastEpisode) return plain
    if (available && !available.has(target)) return plain
    return {
        episodeNumber: target,
        skip: { from: natural, to: target - 1, kinds: filler && recap ? "both" : filler ? "filler" : "recap" },
    }
}

/** "Skipping filler episodes 64–109", "Skipping recap episode 12". */
export function describeEpisodeSkip(skip: NextEpisodeSkip): string {
    const what = skip.kinds === "both" ? "filler and recap" : skip.kinds
    return skip.from === skip.to
        ? `Skipping ${what} episode ${skip.from}`
        : `Skipping ${what} episodes ${skip.from}–${skip.to}`
}

export type NextAiring = { episode: number, airingAt: number }

/** The last episode that has aired, when the schedule says; null when unknown. */
export function lastAiredEpisode(nextAiring: NextAiring | null | undefined, now: number): number | null {
    if (!nextAiring || !(nextAiring.episode > 0)) return null
    return nextAiring.airingAt > now ? nextAiring.episode - 1 : nextAiring.episode
}

/**
 * What the player offers after this episode:
 * - `play`: the episode to play next (with what Skip filler and recaps skips);
 * - `airs`: it hasn't aired yet; `airingAt` (Unix seconds) when the schedule says;
 * - null: there is none (a finished show's last episode) or nothing is known.
 */
export type NextEpisodeOffer =
    | { kind: "play", plan: NextEpisodePlan }
    | { kind: "airs", episodeNumber: number, airingAt: number | null }

/**
 * - `listed`: the episode numbers the player has (its episode list); with
 *   `listedArePlayable` (files on disk) a listed episode plays whatever the
 *   schedule says, and Skip filler only lands on a listed one.
 * - `total`: the anime's episode count, when known (unknown while airing).
 * - `nextAiring`: AniList's next airing episode, when airing.
 * - `now`: the current time in Unix seconds.
 */
export function nextEpisodeOffer(options: {
    current: number | null | undefined
    listed?: readonly number[] | null
    total?: number | null
    nextAiring?: NextAiring | null
    listedArePlayable?: boolean
    now: number
    tags?: NextEpisodeTags | null
    skipFiller?: boolean
}): NextEpisodeOffer | null {
    const { current, listed, total, nextAiring, listedArePlayable, now, tags, skipFiller } = options
    if (current == null || !Number.isFinite(current)) return null
    const candidate = current + 1
    const plan = (natural: number) => planNextEpisode({
        current,
        natural,
        tags,
        skipFiller: !!skipFiller,
        lastEpisode: total,
        available: listedArePlayable && listed ? new Set(listed) : null,
    })
    const isListed = !!listed && listed.includes(candidate)
    if (isListed && listedArePlayable) {
        const playable = plan(candidate)
        return playable && { kind: "play", plan: playable }
    }

    const lastAired = lastAiredEpisode(nextAiring, now)
    // Whether the next episode exists at all, aired or not.
    const exists = isListed
        || (total && total > 0
            ? candidate <= total
            : lastAired !== null && candidate <= Math.max(lastAired, nextAiring!.episode))
    if (!exists) return null
    const target = plan(candidate)
    if (!target) return null
    if (lastAired === null || target.episodeNumber <= lastAired) return { kind: "play", plan: target }
    return {
        kind: "airs",
        episodeNumber: target.episodeNumber,
        airingAt: nextAiring && target.episodeNumber === nextAiring.episode ? nextAiring.airingAt : null,
    }
}

/** "Sun, Nov 30, 9:30 AM" in this browser's time zone, or in `timeZone` (an IANA name) when given. */
export function formatAiringTime(airingAt: number, timeZone?: string): string {
    const options: Intl.DateTimeFormatOptions = {
        weekday: "short",
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
    }
    const date = new Date(airingAt * 1000)
    if (timeZone) {
        try {
            return date.toLocaleString("en-US", { ...options, timeZone })
        }
        catch {
            // RangeError: not a zone this browser knows.
        }
    }
    return date.toLocaleString("en-US", options)
}

/** "Episode 1128 airs Sun, Dec 7, 9:30 AM", or "Episode 1130 hasn't aired yet" when the schedule doesn't say when. */
export function upNextAiringNote(offer: { episodeNumber: number, airingAt: number | null }, timeZone?: string): string {
    const label = `Episode ${offer.episodeNumber}`
    return offer.airingAt ? `${label} airs ${formatAiringTime(offer.airingAt, timeZone)}` : `${label} hasn't aired yet`
}

type ChoosableEpisode = { progressNumber: number, episodeNumber: number, type?: string }

/**
 * The player's next episode from its episode list: the plan of nextEpisodeOffer,
 * mapped to the list. Tags come by episode number (MyAnimeList), "next" counts
 * list progress numbers, so each main episode's tag is moved to its progress
 * number. Falls back to the episode after the current one when the plan's
 * episode isn't in the list; null with `airing` when the next one hasn't aired.
 */
export function chooseNextEpisode<E extends ChoosableEpisode>(options: {
    episodes: readonly E[]
    current: number
    tagsByEpisode: ReadonlyMap<number, EpisodeTags_Kind> | null | undefined
    skipFiller: boolean
    total?: number | null
    nextAiring?: NextAiring | null
    listedArePlayable: boolean
    now: number
}): { nextEpisode: E | null, nextEpisodeSkip: NextEpisodeSkip | null, nextEpisodeAiring: { episodeNumber: number, airingAt: number | null } | null } {
    const { episodes, current, tagsByEpisode } = options
    const natural = episodes.find(ep => ep.progressNumber === current + 1) ?? null
    if (!current) return { nextEpisode: natural, nextEpisodeSkip: null, nextEpisodeAiring: null }
    const tags = new Map<number, EpisodeTags_Kind>()
    if (tagsByEpisode) {
        for (const ep of episodes) {
            const tag = !ep.type || ep.type === "main" ? tagsByEpisode.get(ep.episodeNumber) : undefined
            if (tag && ep.progressNumber > 0) tags.set(ep.progressNumber, tag)
        }
    }
    const offer = nextEpisodeOffer({
        current,
        listed: episodes.map(ep => ep.progressNumber),
        total: options.total,
        nextAiring: options.nextAiring,
        listedArePlayable: options.listedArePlayable,
        now: options.now,
        tags,
        skipFiller: options.skipFiller,
    })
    if (offer?.kind === "airs") return { nextEpisode: null, nextEpisodeSkip: null, nextEpisodeAiring: { episodeNumber: offer.episodeNumber, airingAt: offer.airingAt } }
    if (offer?.kind === "play") {
        const planned = episodes.find(ep => ep.progressNumber === offer.plan.episodeNumber)
        if (planned) return { nextEpisode: planned, nextEpisodeSkip: offer.plan.skip, nextEpisodeAiring: null }
    }
    return { nextEpisode: natural, nextEpisodeSkip: null, nextEpisodeAiring: null }
}
