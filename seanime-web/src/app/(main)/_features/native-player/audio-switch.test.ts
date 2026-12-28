import { describe, expect, it } from "vitest"
import { audioSwitchMode, browserSwitchesAudioTracks } from "./audio-switch"

describe("how the audio menu switches tracks", () => {
    it("Chromium never uses its own switch for a file it plays directly (test-server run)", () => {
        expect(browserSwitchesAudioTracks({ isChromium: true, hasAudioTracksApi: true })).toBe(false)
        expect(browserSwitchesAudioTracks({ isChromium: true, hasAudioTracksApi: false })).toBe(false)
        expect(browserSwitchesAudioTracks({ isChromium: false, hasAudioTracksApi: true })).toBe(true)
        expect(browserSwitchesAudioTracks({ isChromium: false, hasAudioTracksApi: false })).toBe(false)
    })

    it("direct play in Chrome restarts through the server with the track", () => {
        expect(audioSwitchMode({ isHls: false, canSwitchAudioTracks: false, browserFallback: false, restartAvailable: true })).toBe("restart")
        expect(audioSwitchMode({ isHls: false, canSwitchAudioTracks: false, browserFallback: false, restartAvailable: false })).toBe("unavailable")
    })

    it("without the browser check's answer, what the browser is decides", () => {
        expect(audioSwitchMode({ isHls: false, canSwitchAudioTracks: null, browserFallback: false, restartAvailable: true })).toBe("restart")
        expect(audioSwitchMode({ isHls: false, canSwitchAudioTracks: undefined, browserFallback: true, restartAvailable: true })).toBe("browser")
    })

    it("a browser that switches, and playback sessions", () => {
        expect(audioSwitchMode({ isHls: false, canSwitchAudioTracks: true, browserFallback: false, restartAvailable: true })).toBe("browser")
        expect(audioSwitchMode({ isHls: true, canSwitchAudioTracks: false, browserFallback: false, restartAvailable: false })).toBe("hls")
    })
})
