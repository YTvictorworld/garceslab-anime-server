import { describe, expect, it } from "vitest"
import { pickHlsAudioTrack } from "./hls-audio-pick"

const jpn = { id: 0, name: "Japanese", language: "jpn" }
const eng = { id: 1, name: "English", language: "eng" }

describe("the HLS audio rendition the player starts on", () => {
    it("keeps the track the viewer picked over the language preference (#376 review)", () => {
        // After "English" was picked: the session's master marks it DEFAULT and AUTOSELECT.
        const tracks = [{ ...eng, default: true, autoselect: true }, jpn]
        expect(pickHlsAudioTrack(tracks, "jpn,ja")?.id).toBe(1)
    })

    it("follows the language preference when nobody picked a track", () => {
        const tracks = [{ ...jpn, default: true }, eng]
        expect(pickHlsAudioTrack(tracks, "eng")?.id).toBe(1)
        expect(pickHlsAudioTrack(tracks, "fre")?.id).toBe(0)
        expect(pickHlsAudioTrack(tracks, "")?.id).toBe(0)
    })

    it("takes the first rendition without a default, and nothing without renditions", () => {
        expect(pickHlsAudioTrack([jpn, eng], "")?.id).toBe(0)
        expect(pickHlsAudioTrack([], "jpn")).toBeNull()
    })
})
