// Garceslab Anime: which player a torrent or debrid stream starts in (the "playbackType" of the
// start request), shared by the torrent and debrid stream hooks.
//
// - Desktop app (Denshi) with its built-in player: "nativeplayer", as before.
// - Browser with "Play in the browser" (#100, PR 1, the default): "nativeplayer" too. The server
//   plays the stream through its direct stream path, the same as for the desktop app, and the
//   browser's player (NativePlayer, mounted outside the desktop app since this change) shows it.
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
