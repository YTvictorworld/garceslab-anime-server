import { describe, expect, it } from "vitest"
import {
    buildClientProfile,
    CLIENT_PROFILE_MAX_AGE_MS,
    CLIENT_PROFILE_STORAGE_KEY,
    clientProfileFor,
    loadBandwidthKbps,
    loadStoredProfile,
    type ProfileMediaEnv,
    saveBandwidthKbps,
} from "./client-profile"

// Fake browsers: which codec strings MediaCapabilities ("media-source") says play smoothly, and
// which ones canPlayType says "probably" to, inside MP4 and inside Matroska.
type FakeBrowser = {
    isChromium: boolean
    /** Codec strings decoded through Media Source Extensions, with the most channels for audio. */
    mse: Record<string, number | true>
    /** Codec strings decoded but not smoothly (software decoding too slow). */
    notSmooth?: string[]
    /** Codec strings it decodes inside Matroska (null: doesn't open Matroska itself). */
    matroska: string[] | null
    capabilities?: boolean
    audioTracks?: boolean
    mseHls?: boolean
    nativeHls?: boolean
}

function codecOf(type: string): string {
    return type.match(/codecs="([^"]+)"/)?.[1] ?? ""
}

function env(b: FakeBrowser, bandwidthKbps = 0): ProfileMediaEnv {
    return {
        isChromium: b.isChromium,
        canSwitchAudioTracks: !!b.audioTracks,
        mseHls: b.mseHls ?? true,
        bandwidthKbps,
        canPlayType: type => {
            if (type === "video/x-matroska" || type === "video/matroska") return b.matroska ? "maybe" : ""
            if (type === "video/mp4" || type === "video/webm") return "maybe"
            if (type === "application/vnd.apple.mpegurl") return b.nativeHls ? "maybe" : ""
            const codec = codecOf(type)
            if (type.includes("matroska")) return b.matroska?.includes(codec) ? "probably" : ""
            return codec in b.mse ? "probably" : ""
        },
        decodingInfo: b.capabilities === false ? undefined : async config => {
            expect(config.type).toBe("media-source")
            const type = config.video?.contentType ?? config.audio?.contentType ?? ""
            const codec = codecOf(type)
            const max = b.mse[codec]
            if (max === undefined) return { supported: false, smooth: false }
            if (config.audio && typeof max === "number" && Number(config.audio.channels) > max) return { supported: false, smooth: false }
            return { supported: true, smooth: !b.notSmooth?.includes(codec) }
        },
    }
}

const chrome: FakeBrowser = {
    isChromium: true,
    mse: {
        "avc1.42E01E": true, "avc1.4D401F": true, "avc1.640028": true, "avc1.6E0028": true,
        "av01.0.08M.08": true, "av01.0.08M.10": true,
        "mp4a.40.2": 6, "opus": 6, "flac": 6, "mp4a.6B": 2,
    },
    matroska: ["avc1.42E01E", "avc1.4D401F", "avc1.640028", "avc1.6E0028", "av01.0.08M.08", "av01.0.08M.10", "mp4a.40.2", "opus", "flac", "mp3"],
}

const firefox: FakeBrowser = {
    isChromium: false,
    mse: {
        "avc1.42E01E": true, "avc1.4D401F": true, "avc1.640028": true,
        "hvc1.1.6.L120.90": true, "hvc1.2.4.L120.90": true,
        "mp4a.40.2": 6, "opus": 6, "flac": 6, "mp4a.6B": 2,
    },
    // Firefox decodes FLAC in MP4 but not in Matroska.
    matroska: ["avc1.42E01E", "avc1.4D401F", "avc1.640028", "hvc1.1.6.L120.90", "hvc1.2.4.L120.90", "mp4a.40.2", "opus", "mp3"],
}

const edge: FakeBrowser = {
    ...chrome,
    mse: { ...chrome.mse, "hvc1.1.6.L120.90": true, "hvc1.2.4.L120.90": true, "ac-3": 6, "ec-3": 6 },
    matroska: null, // an older Chromium: opens Matroska through its WebM reader without saying so
}

const safari: FakeBrowser = {
    isChromium: false,
    mse: { "avc1.42E01E": true, "avc1.4D401F": true, "avc1.640028": true, "hvc1.1.6.L120.90": true, "hvc1.2.4.L120.90": true, "mp4a.40.2": 6, "ac-3": 6, "ec-3": 6 },
    matroska: null,
    audioTracks: true,
    mseHls: false,
    nativeHls: true,
}

describe("buildClientProfile", () => {
    it("Chrome: H.264 up to High 10, AV1, no HEVC; Matroska; hls.js", async () => {
        const p = await buildClientProfile(env(chrome))
        expect(p.preset).toBe("browser")
        expect(p.containers).toEqual(["mkv", "mp4", "webm", "hls-ts"])
        expect(p.video).toEqual([
            { codec: "h264", maxBitDepth: 10, profiles: ["baseline", "main", "high", "high10"] },
            { codec: "av1", maxBitDepth: 10 },
        ])
        expect(p.audio).toEqual([
            { codec: "aac", maxChannels: 6 },
            { codec: "opus", maxChannels: 6 },
            { codec: "flac", maxChannels: 6 },
            { codec: "mp3", maxChannels: 2 },
        ])
        expect(p.subtitles).toEqual({ text: true, ass: true, image: true })
        expect(p.hls).toBe("mse")
        expect(p.selectsAudioTrack).toBe(false)
        expect(p.bandwidthKbps).toBeUndefined()
    })

    it("Firefox: HEVC through the system's decoders, no High 10; FLAC left out (it can't play it in Matroska)", async () => {
        const p = await buildClientProfile(env(firefox))
        expect(p.video).toEqual([
            { codec: "h264", maxBitDepth: 8, profiles: ["baseline", "main", "high"] },
            { codec: "hevc", maxBitDepth: 10, profiles: ["main", "main10"] },
        ])
        expect(p.audio?.map(a => a.codec)).toEqual(["aac", "opus", "mp3"])
    })

    it("an older Chromium that doesn't say it opens Matroska still lists it; Dolby audio when it decodes it", async () => {
        const p = await buildClientProfile(env(edge))
        expect(p.containers).toContain("mkv")
        expect(p.audio).toContainEqual({ codec: "ac3", maxChannels: 6 })
        expect(p.audio).toContainEqual({ codec: "eac3", maxChannels: 6 })
    })

    it("Safari: no Matroska, HLS played natively, picks audio tracks itself", async () => {
        const p = await buildClientProfile(env(safari))
        expect(p.containers).toEqual(["mp4", "webm", "hls-ts"])
        expect(p.hls).toBe("native")
        expect(p.selectsAudioTrack).toBe(true)
    })

    it("only \"supported and smooth\" counts", async () => {
        const p = await buildClientProfile(env({ ...chrome, notSmooth: ["avc1.6E0028", "av01.0.08M.08", "av01.0.08M.10"] }))
        expect(p.video).toEqual([{ codec: "h264", maxBitDepth: 8, profiles: ["baseline", "main", "high"] }])
    })

    it("without MediaCapabilities, canPlayType answers, and multichannel audio isn't assumed", async () => {
        const p = await buildClientProfile(env({ ...chrome, capabilities: false }))
        expect(p.video?.[0]).toEqual({ codec: "h264", maxBitDepth: 10, profiles: ["baseline", "main", "high", "high10"] })
        expect(p.audio).toContainEqual({ codec: "aac", maxChannels: 2 })
    })

    it("sends the last measured speed of the connection", async () => {
        expect((await buildClientProfile(env(chrome, 3812.4))).bandwidthKbps).toBe(3812)
    })
})

class MemoryStorage {
    data = new Map<string, string>()
    getItem(k: string) { return this.data.get(k) ?? null }
    setItem(k: string, v: string) { this.data.set(k, v) }
}

describe("the profile is kept for a day", () => {
    it("is built once, then read back until it is a day old", async () => {
        const storage = new MemoryStorage()
        let calls = 0
        const counting = env(chrome)
        const decodingInfo = counting.decodingInfo!
        counting.decodingInfo = config => {
            calls++
            return decodingInfo(config)
        }
        const t0 = 1_000_000
        const first = await clientProfileFor(counting, storage, t0)
        const asked = calls
        expect(asked).toBeGreaterThan(0)
        expect(storage.data.has(CLIENT_PROFILE_STORAGE_KEY)).toBe(true)

        const again = await clientProfileFor(counting, storage, t0 + CLIENT_PROFILE_MAX_AGE_MS - 1)
        expect(again).toEqual(first)
        expect(calls).toBe(asked)

        await clientProfileFor(counting, storage, t0 + CLIENT_PROFILE_MAX_AGE_MS)
        expect(calls).toBe(asked * 2)
    })

    it("the stored profile gets the latest speed, never an old one", async () => {
        const storage = new MemoryStorage()
        await clientProfileFor(env(chrome, 2000), storage, 0)
        expect(storage.data.get(CLIENT_PROFILE_STORAGE_KEY)).not.toContain("bandwidthKbps")
        expect((await clientProfileFor(env(chrome, 5000), storage, 10)).bandwidthKbps).toBe(5000)
        expect((await clientProfileFor(env(chrome, 0), storage, 20)).bandwidthKbps).toBeUndefined()
    })

    it("ignores a broken, foreign or future stored profile", () => {
        const storage = new MemoryStorage()
        storage.setItem(CLIENT_PROFILE_STORAGE_KEY, "{not json")
        expect(loadStoredProfile(storage, 0)).toBeNull()
        storage.setItem(CLIENT_PROFILE_STORAGE_KEY, JSON.stringify({ version: 1, savedAt: 0, profile: { preset: "lg-webos" } }))
        expect(loadStoredProfile(storage, 0)).toBeNull()
        storage.setItem(CLIENT_PROFILE_STORAGE_KEY, JSON.stringify({ version: 1, savedAt: 100, profile: { preset: "browser" } }))
        expect(loadStoredProfile(storage, 50)).toBeNull()
        expect(loadStoredProfile(null, 0)).toBeNull()
    })

    it("keeps hls.js's last estimate", () => {
        const storage = new MemoryStorage()
        expect(loadBandwidthKbps(storage)).toBe(0)
        saveBandwidthKbps(storage, 3801.6)
        expect(loadBandwidthKbps(storage)).toBe(3802)
        saveBandwidthKbps(storage, NaN)
        saveBandwidthKbps(storage, -1)
        expect(loadBandwidthKbps(storage)).toBe(3802)
    })
})

describe("the bandwidth hint after Auto's original stalled", () => {
    it("goes under the original's bitrate, so the next start converts", async () => {
        const { bandwidthAfterStall } = await import("./client-profile")
        expect(bandwidthAfterStall(0, 8800)).toBe(7920)
        expect(bandwidthAfterStall(20000, 8800)).toBe(7920)
        expect(bandwidthAfterStall(3000, 8800)).toBe(3000) // already lower: kept
        expect(bandwidthAfterStall(20000, 0)).toBe(0)
        expect(bandwidthAfterStall(20000, undefined)).toBe(0)
    })
})
