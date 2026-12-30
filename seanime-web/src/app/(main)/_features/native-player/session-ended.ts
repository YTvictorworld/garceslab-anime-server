// Garceslab Anime (#100): the server ended this device's viewer session ("viewer-session-ended":
// the profile started playing on another device, the owner stopped it in Settings, the device
// stopped answering). A browser's start holds a viewer session since #100, but the player didn't
// listen: it kept playing what it had buffered and said nothing. A session that only expired
// (idle, disconnected) doesn't stop the player: the server leaves its playback alone too, and the
// player keeps its session alive while it is open (VIEWER_SESSION_TOUCH_MS). Pure
// (session-ended.test.ts).

/** How often an open player tells the server it is still there (the session's idle timeout is 15 min). */
export const VIEWER_SESSION_TOUCH_MS = 4 * 60_000

/** A player paused this long stops keeping its session alive: a forgotten tab gives its slot back. */
export const FORGOTTEN_PAUSE_MS = 2 * 60 * 60_000

/**
 * Whether the open player tells the server it is still there now, and since when it is paused
 * (null: playing). A forgotten paused tab stops after FORGOTTEN_PAUSE_MS.
 */
export function keepSessionAlive(paused: boolean, pausedSince: number | null, now: number): { touch: boolean, pausedSince: number | null } {
    if (!paused) return { touch: true, pausedSince: null }
    const since = pausedSince ?? now
    return { touch: now - since < FORGOTTEN_PAUSE_MS, pausedSince: since }
}

export type ViewerSessionEnded = { sessionId?: string, reason?: string, mediaId?: number, episodeNumber?: number }

type Playing = { media?: { id?: number } | null, episode?: { episodeNumber?: number } | null } | null | undefined

/**
 * The message to show when the ended session is the episode playing, or null to ignore the event
 * (another episode's session, or an end the player already shows: a failed start, the device's
 * own new start).
 */
export function sessionEndedMessage(ev: ViewerSessionEnded | null | undefined, playing: Playing): string | null {
    if (!ev || !playing) return null
    const mediaId = playing.media?.id ?? 0
    const episode = playing.episode?.episodeNumber ?? 0
    if (ev.mediaId && mediaId && ev.mediaId !== mediaId) return null
    if (ev.episodeNumber && episode && ev.episodeNumber !== episode) return null
    switch (ev.reason) {
        case "replaced":
            // #397: each browser tab is a device of its own, so it can be another tab too.
            return "This profile started playing on another device or browser tab."
        case "admin":
            return "This playback was stopped from the server's settings."
        case "profile-gone":
            return "This profile was deleted."
    }
    return null
}
