// Garceslab Anime (#100, plan §9.3 and §8.5): whether the debrid start's "start again" action
// applies to what the browser's player shows, and the key of an episode. Pure (stream-restart.test.ts).

export type RestartTarget = { mediaId: number, episodeNumber: number }

type PlayingInfo = {
    streamType?: string | null
    media?: { id?: number } | null
    episode?: { episodeNumber?: number } | null
}

/** "media:episode": a restart continues only the same episode. */
export function episodeKey(info: PlayingInfo): string {
    return `${info.media?.id ?? ""}:${info.episode?.episodeNumber ?? ""}`
}

/**
 * The restart applies to a debrid stream played directly (no playback session) when it starts the
 * episode playing now.
 */
export function restartApplies(restart: RestartTarget | null | undefined, info: PlayingInfo | null | undefined, inSession: boolean): boolean {
    if (!restart || !info || inSession || info.streamType !== "debrid") return false
    return info.media?.id === restart.mediaId && info.episode?.episodeNumber === restart.episodeNumber
}
