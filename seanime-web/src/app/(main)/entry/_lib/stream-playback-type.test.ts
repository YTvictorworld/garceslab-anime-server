import { describe, expect, it } from "vitest"
import { chooseDebridStreamPlaybackType, chooseStreamPlaybackType, streamsUseBuiltInPlayer, type StreamPlaybackTypeInput } from "./stream-playback-type"

const browser: StreamPlaybackTypeInput = {
    isElectronDesktop: false,
    electronUsesBuiltInPlayer: true, // the stored default; ignored in a browser
    streamingChoice: "browser",
    externalPlayerLink: "",
}
const desktop: StreamPlaybackTypeInput = { ...browser, isElectronDesktop: true }

describe("chooseStreamPlaybackType", () => {
    it("a browser with \"Play in the browser\" plays through the server's direct stream", () => {
        expect(chooseStreamPlaybackType(browser)).toBe("nativeplayer")
        expect(chooseStreamPlaybackType({ ...browser, externalPlayerLink: "vlc://{url}" })).toBe("nativeplayer")
    })

    it("\"Play externally\" and the external player choice keep using the external player link", () => {
        const withLink = { ...browser, externalPlayerLink: "vlc://{url}" }
        expect(chooseStreamPlaybackType({ ...withLink, force: "playbackmanager" })).toBe("externalPlayerLink")
        expect(chooseStreamPlaybackType({ ...withLink, force: "externalPlayerLink" })).toBe("externalPlayerLink")
        expect(chooseStreamPlaybackType({ ...withLink, streamingChoice: "externalPlayerLink" })).toBe("externalPlayerLink")
        // Without a link the browser still asks for the external player (which says to set one).
        expect(chooseStreamPlaybackType({ ...browser, streamingChoice: "externalPlayerLink" })).toBe("externalPlayerLink")
        expect(chooseStreamPlaybackType({ ...browser, force: "playbackmanager" })).toBe("externalPlayerLink")
    })

    it("the parked desktop media player falls back as before", () => {
        expect(chooseStreamPlaybackType({ ...browser, streamingChoice: "default" })).toBe("externalPlayerLink")
        expect(chooseStreamPlaybackType({ ...desktop, electronUsesBuiltInPlayer: false, streamingChoice: "default" })).toBe("nativeplayer")
        expect(chooseStreamPlaybackType({ ...desktop, electronUsesBuiltInPlayer: false, streamingChoice: "default", externalPlayerLink: "vlc://{url}" }))
            .toBe("externalPlayerLink")
    })

    it("the desktop app is unchanged", () => {
        expect(chooseStreamPlaybackType(desktop)).toBe("nativeplayer")
        expect(chooseStreamPlaybackType({ ...desktop, force: "playbackmanager" })).toBe("nativeplayer")
        expect(chooseStreamPlaybackType({ ...desktop, force: "playbackmanager", externalPlayerLink: "vlc://{url}" })).toBe("externalPlayerLink")
        // "browser" stored on the desktop app means nothing there: its own switch decides.
        expect(chooseStreamPlaybackType({ ...desktop, electronUsesBuiltInPlayer: false, externalPlayerLink: "vlc://{url}" })).toBe("externalPlayerLink")
    })
})

describe("streamsUseBuiltInPlayer", () => {
    it("offers \"Play externally\" in a browser playing streams itself, and on the desktop app as before", () => {
        expect(streamsUseBuiltInPlayer(browser)).toBe(true)
        expect(streamsUseBuiltInPlayer({ ...browser, streamingChoice: "externalPlayerLink" })).toBe(false)
        expect(streamsUseBuiltInPlayer(desktop)).toBe(true)
        expect(streamsUseBuiltInPlayer({ ...desktop, electronUsesBuiltInPlayer: false })).toBe(false)
    })
})

describe("chooseDebridStreamPlaybackType", () => {
    it("a browser playing debrid streams itself asks the server to choose how (\"browser\")", () => {
        expect(chooseDebridStreamPlaybackType(browser)).toBe("browser")
        expect(chooseDebridStreamPlaybackType({ ...browser, externalPlayerLink: "vlc://{url}" })).toBe("browser")
    })

    it("the external player and the desktop app are unchanged", () => {
        const withLink = { ...browser, externalPlayerLink: "vlc://{url}" }
        expect(chooseDebridStreamPlaybackType({ ...withLink, force: "playbackmanager" })).toBe("externalPlayerLink")
        expect(chooseDebridStreamPlaybackType({ ...withLink, streamingChoice: "externalPlayerLink" })).toBe("externalPlayerLink")
        expect(chooseDebridStreamPlaybackType(desktop)).toBe("nativeplayer")
        expect(chooseDebridStreamPlaybackType({ ...desktop, force: "playbackmanager", externalPlayerLink: "vlc://{url}" })).toBe("externalPlayerLink")
    })
})
