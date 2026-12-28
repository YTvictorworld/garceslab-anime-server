/**
 * Garceslab Anime: the "Upcoming episodes" cards (Schedule page and the home's
 * "Upcoming Library Episodes" row) follow the TV app's rules
 * (src/components/tv/tv-upcoming-episodes.ts): only airing shows the profile
 * is watching and is caught up on (its progress is the last aired episode),
 * soonest first, each with a countdown to its next episode. Seanime listed
 * every show on the lists with a next episode, also the ones not started or
 * far behind. Pure, unit-tested in upcoming-episodes.test.ts.
 */

type UpcomingLike = {
    mediaId: number
    episodeNumber: number
    /** Unix seconds. */
    airingAt: number
    baseAnime?: { status?: string | null, isAdult?: boolean | null } | null
}

type ListDataLike = { status?: string | null, progress?: number | null }

/**
 * The server's upcoming episodes the cards show: shows on the "Watching" list
 * (CURRENT) that are airing and whose progress + 1 is the next episode,
 * soonest first. Adult shows only when the profile allows them.
 */
export function pickUpcomingEpisodes<T extends UpcomingLike>(
    episodes: readonly (T | null | undefined)[] | null | undefined,
    listDataById: Readonly<Record<string, ListDataLike | undefined>>,
    options: { allowAdult?: boolean } = {},
): T[] {
    const items: T[] = []
    const seen = new Set<number>()
    for (const item of episodes ?? []) {
        if (!item || seen.has(item.mediaId)) continue
        const listData = listDataById[String(item.mediaId)]
        if (listData?.status !== "CURRENT") continue
        const media = item.baseAnime
        if (media?.isAdult && !options.allowAdult) continue
        if (media?.status && media.status !== "RELEASING") continue
        const progress = listData.progress ?? 0
        if (!(item.episodeNumber > 0) || !(item.airingAt > 0) || progress + 1 !== item.episodeNumber) continue
        seen.add(item.mediaId)
        items.push(item)
    }
    return items.sort((left, right) => left.airingAt - right.airingAt)
}

/** True once the episode's airing time has passed. `now` is in milliseconds. */
export function hasAired(airingAt: number, now: number) {
    return airingAt * 1000 <= now
}

/** "in 3 days", "in 5 h 20 min", "in 12 min", "in less than a minute". */
export function formatTimeUntil(airingAt: number, now: number) {
    const minutes = Math.ceil((airingAt * 1000 - now) / 60000)
    if (minutes <= 1) return "in less than a minute"
    if (minutes < 60) return `in ${minutes} min`
    const hours = Math.floor(minutes / 60)
    if (hours < 24) {
        const rest = minutes % 60
        return rest > 0 ? `in ${hours} h ${rest} min` : `in ${hours} h`
    }
    const days = Math.round(hours / 24)
    return days === 1 ? "in 1 day" : `in ${days} days`
}

/**
 * When a card's countdown next needs redrawing: each minute, or the moment the
 * episode airs if that is sooner. Null once it has aired.
 */
export function nextLabelUpdateDelay(airingAt: number, now: number) {
    const left = airingAt * 1000 - now
    if (left <= 0) return null
    return Math.max(1000, Math.min(60 * 1000, left + 500))
}
