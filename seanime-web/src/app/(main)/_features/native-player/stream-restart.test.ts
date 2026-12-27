import { describe, expect, it } from "vitest"
import headers from "./__fixtures__/release-headers.json"
import {
    CLIENT_PROFILE_STORAGE_KEY,
    CodecFailures,
    decodeFailureEvidence,
    failingCodec,
    loadStoredProfile,
    markCodecUnsupported,
    profileCodecOfAudioTrack,
    profileCodecOfVideoTrack,
    saveStoredProfile,
    withoutCodec,
} from "./client-profile"
import { episodeKey, restartApplies, restartRequest, runRestart } from "./stream-restart"
import type { DebridClient_ClientProfileBody } from "@/api/generated/types"

type Header = { mkvMetadata: { videoTracks: any[], audioTracks: any[] } }
const fixtures = headers as unknown as Record<string, Header>
const mkv = (name: string) => fixtures[name].mkvMetadata

const chromeProfile: DebridClient_ClientProfileBody = {
    preset: "browser",
    containers: ["mkv", "mp4", "hls-ts"],
    video: [
        { codec: "h264", maxBitDepth: 10, profiles: ["baseline", "main", "high", "high10"] },
        { codec: "hevc", maxBitDepth: 10, profiles: ["main", "main10"] },
        { codec: "av1", maxBitDepth: 10 },
    ],
    audio: [{ codec: "aac", maxChannels: 6 }, { codec: "flac", maxChannels: 6 }, { codec: "opus", maxChannels: 6 }],
    subtitles: { text: true, ass: true, image: true },
    hls: "mse",
}

describe("the codecs of a release, as the profile names them (§8.5)", () => {
    it("reads the video's profile from the generated test videos' headers", () => {
        expect(profileCodecOfVideoTrack(mkv("h264-aac.mkv").videoTracks[0])).toEqual({ kind: "video", codec: "h264", profile: "high", bitDepth: 8 })
        expect(profileCodecOfVideoTrack(mkv("hi10p-flac51.mkv").videoTracks[0])).toEqual({ kind: "video", codec: "h264", profile: "high10", bitDepth: 10 })
        expect(profileCodecOfVideoTrack(mkv("hevc10-opus.mkv").videoTracks[0])).toEqual({ kind: "video", codec: "hevc", profile: "main10", bitDepth: 10 })
        expect(profileCodecOfVideoTrack({ codecID: "V_MPEG2" })).toBeNull()
    })

    it("names the audio codecs", () => {
        expect(profileCodecOfAudioTrack(mkv("hi10p-flac51.mkv").audioTracks[0])).toEqual({ kind: "audio", codec: "flac" })
        expect(profileCodecOfAudioTrack(mkv("h264-eac3.mkv").audioTracks[0])).toEqual({ kind: "audio", codec: "eac3" })
        expect(profileCodecOfAudioTrack({ codecID: "A_DTS" })).toBeNull()
    })

    it("blames the video when no picture was decoded, else the audio track playing", () => {
        const hi10p = mkv("hi10p-flac51.mkv")
        expect(failingCodec(hi10p, false, null)).toEqual({ kind: "video", codec: "h264", profile: "high10", bitDepth: 10 })
        expect(failingCodec(hi10p, true, hi10p.audioTracks[0].number)).toEqual({ kind: "audio", codec: "flac" })
        const dual = mkv("h264-dual-audio.mkv")
        expect(failingCodec(dual, true, dual.audioTracks[1].number)).toEqual(profileCodecOfAudioTrack(dual.audioTracks[1]))
        expect(failingCodec(null, true, null)).toBeNull()
    })
})

describe("the failing codec is taken out of the profile", () => {
    it("a video profile leaves its codec's list, and 10-bit goes with the last 10-bit profile", () => {
        const p = withoutCodec(chromeProfile, { kind: "video", codec: "h264", profile: "high10", bitDepth: 10 })
        expect(p.video?.[0]).toEqual({ codec: "h264", maxBitDepth: 8, profiles: ["baseline", "main", "high"] })
        expect(p.video?.[1]).toEqual(chromeProfile.video?.[1])
    })

    it("the last profile takes the codec with it; an unknown one too", () => {
        const one = { ...chromeProfile, video: [{ codec: "hevc", maxBitDepth: 10, profiles: ["main10"] }] }
        expect(withoutCodec(one, { kind: "video", codec: "hevc", profile: "main10", bitDepth: 10 }).video).toEqual([])
        expect(withoutCodec(chromeProfile, { kind: "video", codec: "h264", profile: "", bitDepth: 8 }).video?.map(v => v.codec)).toEqual(["hevc", "av1"])
    })

    it("AV1 (no profile list) loses its 10-bit, then itself", () => {
        const ten = withoutCodec(chromeProfile, { kind: "video", codec: "av1", profile: "", bitDepth: 10 })
        expect(ten.video?.[2]).toEqual({ codec: "av1", maxBitDepth: 8 })
        expect(withoutCodec(ten, { kind: "video", codec: "av1", profile: "", bitDepth: 8 }).video?.map(v => v.codec)).toEqual(["h264", "hevc"])
    })

    it("an audio codec leaves the list", () => {
        expect(withoutCodec(chromeProfile, { kind: "audio", codec: "flac" }).audio?.map(a => a.codec)).toEqual(["aac", "opus"])
    })

    it("is kept in the stored profile, which the next start reads", () => {
        const data = new Map<string, string>()
        const storage = { getItem: (k: string) => data.get(k) ?? null, setItem: (k: string, v: string) => void data.set(k, v) }
        expect(markCodecUnsupported(storage, { kind: "audio", codec: "flac" }, 0)).toBeNull() // nothing stored yet
        saveStoredProfile(storage, chromeProfile, 1000)
        markCodecUnsupported(storage, { kind: "audio", codec: "flac" }, 2000)
        expect(loadStoredProfile(storage, 3000)?.audio?.map(a => a.codec)).toEqual(["aac", "opus"])
        // it keeps the day it was built on
        expect(JSON.parse(data.get(CLIENT_PROFILE_STORAGE_KEY)!).savedAt).toBe(1000)
    })
})

describe("starting the same episode again", () => {
    const info = { streamType: "debrid", media: { id: 21 }, episode: { episodeNumber: 3 } }

    it("applies to the debrid episode played directly", () => {
        expect(restartApplies({ mediaId: 21, episodeNumber: 3 }, info, false)).toBe(true)
        expect(episodeKey(info)).toBe("21:3")
    })

    it("not to a playback session, a torrent stream, another episode, or without a restart", () => {
        expect(restartApplies({ mediaId: 21, episodeNumber: 3 }, info, true)).toBe(false)
        expect(restartApplies({ mediaId: 21, episodeNumber: 3 }, { ...info, streamType: "torrent" }, false)).toBe(false)
        expect(restartApplies({ mediaId: 21, episodeNumber: 4 }, info, false)).toBe(false)
        expect(restartApplies(null, info, false)).toBe(false)
        expect(restartApplies({ mediaId: 21, episodeNumber: 3 }, null, false)).toBe(false)
    })
})

describe("the restart's request", () => {
    it("reuses the playing release, even for an auto-selected episode, and reads the profile again", () => {
        const first = {
            mediaId: 21, episodeNumber: 3, aniDBEpisode: "3", autoSelect: true, torrent: undefined, fileId: "",
            playbackType: "browser", clientId: "laptop", clientProfile: { preset: "browser" }, qualityByNetwork: { home: "original" },
        }
        expect(restartRequest(first, { audioTrack: 3 })).toEqual({
            mediaId: 21, episodeNumber: 3, aniDBEpisode: "3", autoSelect: true, torrent: undefined, fileId: "",
            playbackType: "browser", clientId: "laptop", audioTrack: 3, reuseRelease: true,
        })
        expect(restartRequest(first, {}).reuseRelease).toBe(true)
    })

    it("a quality picked during direct play, or the stall, goes with that restart only (batch 4)", () => {
        const first = { mediaId: 21, episodeNumber: 3, playbackType: "browser", clientId: "laptop" }
        const stalled = restartRequest(first, { quality: "auto", originalStalled: true })
        expect(stalled).toMatchObject({ quality: "auto", originalStalled: true, reuseRelease: true })
        // The next restart (another audio track) starts from that request: the stall isn't kept.
        const next = restartRequest(stalled, { audioTrack: 3 })
        expect(next).not.toHaveProperty("originalStalled")
        expect(next).not.toHaveProperty("quality")
    })
})

describe("a codec is blamed only on evidence, and stored only after two episodes (step 13 review)", () => {
    it("an error before the metadata (an HTTP error of the stream) blames nothing", () => {
        expect(decodeFailureEvidence(0, 0)).toBe(false)
        expect(decodeFailureEvidence(undefined, undefined)).toBe(false)
        expect(decodeFailureEvidence(1, 0)).toBe(true) // HAVE_METADATA
        expect(decodeFailureEvidence(0, 12)).toBe(true) // frames were decoded
    })

    it("a failure counts once per episode; the second episode stores it", () => {
        const f = new CodecFailures()
        const high10 = { kind: "video" as const, codec: "h264", profile: "high10", bitDepth: 10 }
        expect(f.record(high10, "21:3")).toBe(false)
        expect(f.record(high10, "21:3")).toBe(false) // the same episode again
        expect(f.record({ kind: "audio", codec: "flac" }, "21:4")).toBe(false) // another codec
        expect(f.record(high10, "21:4")).toBe(true) // another episode
    })

    it("a later restart keeps the codecs taken out for this episode", () => {
        const flac = { kind: "audio", codec: "flac" }
        const first = { mediaId: 21, episodeNumber: 3, withoutCodecs: [flac], playbackType: "browser" }
        expect(restartRequest(first, { audioTrack: 4 })).toMatchObject({ withoutCodecs: [flac], audioTrack: 4, reuseRelease: true })
    })
})

describe("a dropped restart", () => {
    it("clears what was shown for it; a restart that ran doesn't", async () => {
        let cleared = 0
        expect(await runRestart(async () => false, () => cleared++)).toBe(false)
        expect(cleared).toBe(1)
        expect(await runRestart(async () => true, () => cleared++)).toBe(true)
        expect(cleared).toBe(1)
    })
})
