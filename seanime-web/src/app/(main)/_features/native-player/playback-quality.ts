// Garceslab Anime (#100, plan §4.2, §4.4 and §9.2): the browser player's quality menu for a
// playback session (an episode the server repackages or converts): Auto, Original, 1080p, 720p
// and 480p, only the ones the session offers. Picking one asks the server for a new decision
// (PATCH {quality}); "Auto" lets hls.js switch between the converted tiers by the measured speed
// and shows the tier playing now ("Auto (720p)"). When the connection carries the original (or its
// speed isn't known yet), Auto plays the original copied ("Auto (Original)") and steps down to a
// converted tier if it stalls (original-stall.ts). Away from home (tailnet, internet) the player
// starts on Auto, at home on Original; a choice the person made is remembered by this browser.
//
// Pure functions (playback-quality.test.ts).

import type { Playback_ConversionStatus, Playback_PlaybackSession } from "@/api/generated/types"

export type PlaybackQuality = "auto" | "original" | "1080p" | "720p" | "480p"

/** The menu's order (plan §9.2). */
export const QUALITY_ORDER: PlaybackQuality[] = ["auto", "original", "1080p", "720p", "480p"]

export function isPlaybackQuality(v: unknown): v is PlaybackQuality {
    return typeof v === "string" && (QUALITY_ORDER as string[]).includes(v)
}

/** The quality the server starts on when the browser sends none: Original at home, else Auto. */
export function defaultQualityFor(network: string | null | undefined): PlaybackQuality {
    return network === "lan" ? "original" : "auto"
}

/** "about 9 Mbps", "about 1.5 Mbps" (the source's bitrate next to Original). */
export function aboutMbps(kbps: number | null | undefined): string {
    if (!kbps || kbps <= 0) return ""
    const mbps = kbps / 1000
    const shown = mbps >= 10 || Math.abs(mbps - Math.round(mbps)) < 0.25 ? String(Math.round(mbps)) : mbps.toFixed(1)
    return `about ${shown} Mbps`
}

/**
 * Whether the server played the original instead of the converted quality asked for (no free
 * conversion slot, too hot, conversion unavailable): the session says so with a notice.
 */
export function steppedDown(session: Pick<Playback_PlaybackSession, "quality" | "notice">, requested: PlaybackQuality): boolean {
    return requested !== "original" && session.quality === "original" && !!session.notice
}

/** The quality the menu shows as chosen: what was asked for, even when it stepped down. */
export function chosenQuality(session: Pick<Playback_PlaybackSession, "quality" | "notice">, requested: PlaybackQuality): PlaybackQuality {
    if (steppedDown(session, requested)) return requested
    return isPlaybackQuality(session.quality) ? session.quality : requested
}

/**
 * Whether Auto plays the original, copied by the server (the connection carries it, or its speed
 * isn't known yet): a stall then asks the server to convert (original-stall.ts).
 */
export function autoPlaysOriginal(session: Pick<Playback_PlaybackSession, "quality" | "path"> | null | undefined): boolean {
    return !!session && session.quality === "auto" && session.path !== "full"
}

const tierLabel: Record<PlaybackQuality, string> = {
    auto: "Auto",
    original: "Original",
    "1080p": "1080p",
    "720p": "720p",
    "480p": "480p",
}

/** The label of the chosen quality ("Auto (720p)" while Auto plays the 720p tier). */
export function qualityLabel(quality: PlaybackQuality, playingTier: string | null | undefined, session?: Pick<Playback_PlaybackSession, "quality" | "notice" | "path">): string {
    if (quality === "auto") {
        // Stepped down, or the connection carries the original: Auto plays the original.
        if (session && (steppedDown(session, "auto") || autoPlaysOriginal(session))) return "Auto (Original)"
        return playingTier ? `Auto (${playingTier})` : "Auto"
    }
    return tierLabel[quality]
}

export type QualityMenuOption = { value: PlaybackQuality, label: string, moreInfo?: string }

/** The menu: the session's qualities in the menu's order, with the source's bitrate next to Original. */
export function qualityMenuOptions(
    session: Pick<Playback_PlaybackSession, "qualities" | "quality" | "notice" | "path" | "sourceBitrateKbps">,
    requested: PlaybackQuality,
    playingTier: string | null | undefined,
): QualityMenuOption[] {
    const offered = new Set((session.qualities ?? []).filter(isPlaybackQuality))
    if (offered.size === 0) return []
    const chosen = chosenQuality(session, requested)
    return QUALITY_ORDER.filter(q => offered.has(q)).map(q => {
        const option: QualityMenuOption = { value: q, label: q === "auto" && chosen === "auto" ? qualityLabel("auto", playingTier, session) : tierLabel[q] }
        if (q === "original") {
            const about = aboutMbps(session.sourceBitrateKbps)
            if (about) option.moreInfo = about
        }
        return option
    })
}

/**
 * On Auto, stepped down to the original: whether to ask again now (plan §4.4: the player keeps
 * checking every 30 s and moves to a converted tier when a slot frees). Only when the server says
 * conversion works, isn't too hot and has a free slot, so the episode isn't reloaded for nothing.
 */
export function shouldRetryAuto(
    session: Pick<Playback_PlaybackSession, "quality" | "notice">,
    requested: PlaybackQuality,
    status: Pick<Playback_ConversionStatus, "ready" | "tooHot" | "running" | "maxSimultaneousConversions"> | null | undefined,
): boolean {
    if (requested !== "auto" || !steppedDown(session, requested) || !status) return false
    return status.ready && !status.tooHot && status.maxSimultaneousConversions > status.running
}

/** The converted tier a playlist address belongs to ("…/720p/index.m3u8?token=…" → "720p"). */
export function tierFromPlaylistUrl(url: string | null | undefined): string | null {
    const m = (url ?? "").match(/\/(\d{3,4}p|original)\/index\.m3u8(?:$|[?#])/i)
    if (!m) return null
    return m[1].toLowerCase() === "original" ? "Original" : m[1].toLowerCase()
}

//
// The person's choice, remembered by this browser per place: at home (the LAN) and away (the
// tailnet, the internet). A pick made at home never applies away: the original that plays at home
// would stall on the slower connection (step 13 review). The server picks the one for where the
// device is now (the start sends both).
//

export type NetworkClass = "home" | "away"

/** Where the device is for a remembered pick: "home" on the LAN, "away" elsewhere (the server's split). */
export function networkClass(network: string | null | undefined): NetworkClass {
    return network === "lan" ? "home" : "away"
}

export const QUALITY_STORAGE_KEYS: Record<NetworkClass, string> = {
    home: "garceslab-playback-quality-home",
    away: "garceslab-playback-quality-away",
}

export type KeyValueStorage = Pick<Storage, "getItem" | "setItem">

/** The quality the person picked last at home or away in this browser (null: never, the server's default). */
export function loadChosenQuality(storage: KeyValueStorage | null, where: NetworkClass): PlaybackQuality | null {
    try {
        const v = storage?.getItem(QUALITY_STORAGE_KEYS[where])
        return isPlaybackQuality(v) ? v : null
    }
    catch {
        return null
    }
}

export function saveChosenQuality(storage: KeyValueStorage | null, where: NetworkClass, quality: PlaybackQuality) {
    try {
        storage?.setItem(QUALITY_STORAGE_KEYS[where], quality)
    }
    catch {
        // private window or full storage: not remembered
    }
}

/** Both remembered picks, for a start (the server uses the one for where the device is). */
export function chosenQualities(storage: KeyValueStorage | null): Partial<Record<NetworkClass, PlaybackQuality>> {
    const out: Partial<Record<NetworkClass, PlaybackQuality>> = {}
    for (const where of ["home", "away"] as NetworkClass[]) {
        const q = loadChosenQuality(storage, where)
        if (q) out[where] = q
    }
    return out
}

/** The quality this player asked for on this network: the pick remembered there, else the network's default. */
export function requestedQuality(storage: KeyValueStorage | null, network: string | null | undefined): PlaybackQuality {
    return loadChosenQuality(storage, networkClass(network)) ?? defaultQualityFor(network)
}

/** A session's address made absolute for the player ("{{SERVER_URL}}" is replaced by VideoCore). */
export function sessionStreamUrl(playUrl: string): string {
    return playUrl.startsWith("{{SERVER_URL}}") ? playUrl : "{{SERVER_URL}}" + playUrl
}

/** Whether a "watch" event is a playback session (HLS from the server's converter). */
export function isPlaybackSessionWatch(info: { mimeType?: string | null, streamUrl?: string | null }): boolean {
    return (info.mimeType ?? "").toLowerCase() === "application/vnd.apple.mpegurl" && (info.streamUrl ?? "").includes("/api/v1/playback/hls/")
}

/** A session link's revision (its "r" parameter: the server counts the session's reopenings); -1 when absent. */
export function playUrlRevision(playUrl: string | null | undefined): number {
    const m = (playUrl ?? "").match(/[?&]r=(\d+)(?:&|#|$)/)
    return m ? Number(m[1]) : -1
}

/**
 * Whether an answer about the session is older than the decision the player has: a 30 s check
 * that took long can arrive after a quality change, and must not undo it.
 */
export function isOlderDecision(answer: { playUrl?: string | null }, current: { playUrl?: string | null }): boolean {
    return playUrlRevision(answer.playUrl) < playUrlRevision(current.playUrl)
}

/**
 * Whether the player reloads its stream after a quality change: when the session was reopened (its
 * link's revision changed; the token changes on every answer), except on
 * Auto's automatic retry that the server answered with the same step-down (nothing to gain from
 * reloading the original it already plays).
 */
export function shouldReloadAfterChange(
    automatic: boolean,
    answer: Pick<Playback_PlaybackSession, "quality" | "notice" | "playUrl">,
    asked: PlaybackQuality,
    currentStreamUrl: string | null | undefined,
): boolean {
    if (!answer.playUrl) return false
    if (automatic && steppedDown(answer, asked)) return false
    // The revision, not the whole link: the link's token is signed again on every answer.
    return playUrlRevision(answer.playUrl) !== playUrlRevision(currentStreamUrl)
}

/**
 * hls.js's buffer for a stream (#100, test-server run): hls.js buffers up to maxBufferSize (60 MB)
 * worth of a low-bitrate tier, more than five minutes of 480p, and the server converts what it is
 * asked for, so a playback session ran minutes ahead of the viewer. A playback session's buffer
 * stays near a minute; other HLS streams keep hls.js's defaults.
 */
export function hlsBufferConfig(url: string | null | undefined): { maxBufferLength?: number, maxMaxBufferLength?: number } {
    if (!(url ?? "").includes("/api/v1/playback/hls/")) return {}
    return { maxBufferLength: 30, maxMaxBufferLength: 60 }
}
