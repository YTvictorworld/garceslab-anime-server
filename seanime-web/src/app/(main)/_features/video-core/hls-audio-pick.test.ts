import { describe, expect, it } from "vitest"
import { pickHlsAudioTrack } from "./hls-audio-pick"

const jpn = { id: 0, name: "Japanese", language: "jpn" }
const eng = { id: 1, name: "English", language: "eng" }
const SESSION = "{{SERVER_URL}}/api/v1/playback/hls/s1/master.m3u8?token=T&r=1"

describe("the HLS audio rendition the player starts on", () => {
    it("keeps the track the viewer picked over the language preference (#376 review)", () => {
        // After "English" was picked: the session's master marks it DEFAULT and AUTOSELECT.
        const tracks = [{ ...eng, default: true, autoselect: true }, jpn]
        expect(pickHlsAudioTrack(tracks, "jpn,ja", SESSION)?.id).toBe(1)
    })

    it("ignores another server's AUTOSELECT (an online stream's playlist)", () => {
        const tracks = [{ ...eng, default: true, autoselect: true }, { ...jpn, autoselect: false }]
        expect(pickHlsAudioTrack(tracks, "jpn", "https://cdn.example/stream/master.m3u8")?.id).toBe(0)
        expect(pickHlsAudioTrack(tracks, "jpn")?.id).toBe(0)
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
