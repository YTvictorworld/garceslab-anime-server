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

/**
 * The request that starts the playing episode again: the first start's request with the changes,
 * asking the server to reuse the release and file it plays (no auto-select: another release could
 * have other audio tracks), without the capability profile and qualities (read again then).
 */
/**
 * Runs a restart and, when it was dropped (another start is still running: one start at a time),
 * calls onDropped, so the loading text shown for it doesn't stay (step 13 review).
 */
export async function runRestart(run: () => Promise<boolean>, onDropped: () => void): Promise<boolean> {
    const ran = await run()
    if (!ran) onDropped()
    return ran
}

export function restartRequest<T extends Record<string, unknown>>(first: T, changes: Record<string, unknown>): Record<string, unknown> {
    // originalStalled belongs to the restart that asked for it, never to a later one.
    const { clientProfile: _p, quality: _q, qualityByNetwork: _qn, reuseRelease: _r, preload: _pre, originalStalled: _os, ...request } = first as Record<string, unknown>
    return { ...request, ...changes, reuseRelease: true }
}
