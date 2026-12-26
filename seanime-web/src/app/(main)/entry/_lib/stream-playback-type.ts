// Garceslab Anime: which player a torrent or debrid stream starts in (the "playbackType" of the
// start request), shared by the torrent and debrid stream hooks.
//
// - Desktop app (Denshi) with its built-in player: "nativeplayer", as before.
// - Browser with "Play in the browser" (#100, PR 1, the default): "nativeplayer" too for torrent
//   streams. The server plays the stream through its direct stream path, the same as for the
//   desktop app, and the browser's player (NativePlayer, mounted outside the desktop app since
//   this change) shows it. Debrid streams ask for "browser" instead (#100, PR 2): the start sends
//   what the browser plays and the quality, and the server chooses how it plays here (directly,
//   repackaged, or converted; chooseDebridStreamPlaybackType).
// - "External player link": the link, when one is set.
// - "default" (the desktop media player) is parked (#143): the external player link if one is
//   set, otherwise the desktop app's built-in player, otherwise (a browser) the browser's player.

/** The "Torrent & Debrid Streaming" choices, as stored (playback.atoms.tsx). */
export type StoredStreamingChoice = "browser" | "externalPlayerLink" | "default" | string

export type StreamPlaybackTypeInput = {
    isElectronDesktop: boolean
    /** The desktop app's "built-in player" switch is on (ElectronPlaybackMethod.NativePlayer). */
    electronUsesBuiltInPlayer: boolean
    streamingChoice: StoredStreamingChoice
    externalPlayerLink: string | null | undefined
    /** A one-off choice from a menu ("Play externally" passes "playbackmanager"). */
    force?: "playbackmanager" | "nativeplayer" | "externalPlayerLink"
}

export type StreamPlaybackType = "nativeplayer" | "externalPlayerLink"

export function chooseStreamPlaybackType(input: StreamPlaybackTypeInput): StreamPlaybackType {
    const { isElectronDesktop, electronUsesBuiltInPlayer, streamingChoice, force } = input
    const hasLink = !!input.externalPlayerLink?.length

    if ((!force && isElectronDesktop && electronUsesBuiltInPlayer) || force === "nativeplayer") {
        return "nativeplayer"
    }
    if (!force && !isElectronDesktop && streamingChoice === "browser") {
        return "nativeplayer"
    }
    if (hasLink && ((!force && streamingChoice === "externalPlayerLink") || force === "externalPlayerLink")) {
        return "externalPlayerLink"
    }
    // "Play externally" and the parked desktop media player: the external player link when set,
    // and always in a browser (which then asks for one to be set).
    if (hasLink || !isElectronDesktop) {
        return "externalPlayerLink"
    }
    return "nativeplayer"
}

/** Whether streams play in a built-in player here, so the "Play externally" menu item is offered. */
export function streamsUseBuiltInPlayer(input: Omit<StreamPlaybackTypeInput, "externalPlayerLink" | "force">): boolean {
    if (input.isElectronDesktop) return input.electronUsesBuiltInPlayer
    return input.streamingChoice === "browser"
}

export type DebridStreamPlaybackType = StreamPlaybackType | "browser"

/**
 * A debrid stream's playback type (#100, PR 2): where a torrent stream would play in the browser's
 * own player, a debrid stream asks for "browser", so the server decides with the browser's
 * capability profile how it plays (and offers the quality menu). The desktop app is unchanged.
 */
export function chooseDebridStreamPlaybackType(input: StreamPlaybackTypeInput): DebridStreamPlaybackType {
    const type = chooseStreamPlaybackType(input)
    return type === "nativeplayer" && !input.isElectronDesktop ? "browser" : type
}
