import type { Playback_PlaybackSession } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import {
    aboutMbps,
    hlsBufferConfig,
    autoPlaysOriginal,
    chosenQuality,
    defaultQualityFor,
    isOlderDecision,
    playUrlRevision,
    isPlaybackSessionWatch,
    loadChosenQuality,
    chosenQualities,
    networkClass,
    QUALITY_STORAGE_KEYS,
    qualityLabel,
    qualityMenuOptions,
    requestedQuality,
    saveChosenQuality,
    sessionStreamUrl,
    shouldReloadAfterChange,
    shouldRetryAuto,
    steppedDown,
    tierFromPlaylistUrl,
} from "./playback-quality"

// The server's notices (plan §4.4, application/playbacksession/errors.go).
const NOTICE_BUSY = "The server is converting other videos right now, so this plays at the original quality."
const NOTICE_HOT = "The server is too hot to convert video right now, so this plays at the original quality."

class MemoryStorage {
    data = new Map<string, string>()
    getItem(k: string) { return this.data.get(k) ?? null }
    setItem(k: string, v: string) { this.data.set(k, v) }
}

function session(over: Partial<Playback_PlaybackSession> = {}): Playback_PlaybackSession {
    return {
        sessionId: "s1",
        path: "full",
        quality: "auto",
        qualities: ["original", "1080p", "720p", "480p", "auto"],
        video: { action: "encode", codec: "h264", tiers: ["1080p", "720p", "480p"] },
        audio: { action: "copy", track: 1, codec: "aac", channels: 2 },
        reasons: ["Auto quality chosen; the server converts the video"],
        notice: "",
        sourceBitrateKbps: 8800,
        playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=t",
        network: "tailnet",
        ...over,
    }
}

describe("default quality: Original at home, Auto away", () => {
    it("follows the network the server saw", () => {
        expect(defaultQualityFor("lan")).toBe("original")
        expect(defaultQualityFor("tailnet")).toBe("auto")
        expect(defaultQualityFor("internet")).toBe("auto")
        expect(defaultQualityFor("")).toBe("auto")
    })

    it("a pick the person made applies where it was made: home or away", () => {
        const storage = new MemoryStorage()
        expect(requestedQuality(storage, "lan")).toBe("original")
        expect(requestedQuality(storage, "tailnet")).toBe("auto")
        saveChosenQuality(storage, "home", "720p")
        expect(requestedQuality(storage, "lan")).toBe("720p")
        expect(requestedQuality(storage, "tailnet")).toBe("auto", "a pick made at home doesn't follow the device away")
        saveChosenQuality(storage, "away", "480p")
        expect(requestedQuality(storage, "internet")).toBe("480p")
        expect(networkClass("lan")).toBe("home")
        expect(networkClass("tailnet")).toBe("away")
        expect(networkClass(undefined)).toBe("away")
    })
})

describe("the quality menu", () => {
    it("lists the session's qualities in the menu's order, with the source's bitrate next to Original", () => {
        expect(qualityMenuOptions(session(), "auto", null)).toEqual([
            { value: "auto", label: "Auto" },
            { value: "original", label: "Original", moreInfo: "about 9 Mbps" },
            { value: "1080p", label: "1080p" },
            { value: "720p", label: "720p" },
            { value: "480p", label: "480p" },
        ])
    })

    it("only offers the tiers the session has (a 720p release: 720p and 480p)", () => {
        const s = session({ qualities: ["original", "720p", "480p", "auto"], quality: "original", sourceBitrateKbps: 0 })
        expect(qualityMenuOptions(s, "original", null)).toEqual([
            { value: "auto", label: "Auto" },
            { value: "original", label: "Original" },
            { value: "720p", label: "720p" },
            { value: "480p", label: "480p" },
        ])
    })

    it("ignores qualities it doesn't know, and has no menu without qualities", () => {
        expect(qualityMenuOptions(session({ qualities: ["original", "1440p"] }), "original", null).map(o => o.value)).toEqual(["original"])
        expect(qualityMenuOptions(session({ qualities: [] }), "auto", null)).toEqual([])
        expect(qualityMenuOptions(session({ qualities: undefined }), "auto", null)).toEqual([])
    })

    it("on Auto, shows the tier playing now", () => {
        expect(qualityLabel("auto", "720p")).toBe("Auto (720p)")
        expect(qualityLabel("auto", null)).toBe("Auto")
        expect(qualityMenuOptions(session(), "auto", "480p")[0]).toEqual({ value: "auto", label: "Auto (480p)" })
        // Not on Auto: the entry is plain "Auto".
        expect(qualityMenuOptions(session({ quality: "720p" }), "720p", "720p")[0]).toEqual({ value: "auto", label: "Auto" })
        expect(qualityLabel("720p", "480p")).toBe("720p")
    })

    it("rounds the bitrate like a person would", () => {
        expect(aboutMbps(8800)).toBe("about 9 Mbps")
        expect(aboutMbps(1500)).toBe("about 1.5 Mbps")
        expect(aboutMbps(12400)).toBe("about 12 Mbps")
        expect(aboutMbps(0)).toBe("")
    })
})

describe("Auto playing the original (the connection carries it, or its speed isn't known yet)", () => {
    it("the menu says Auto (Original), with no notice", () => {
        const s = session({ quality: "auto", path: "remux", video: { action: "copy", codec: "h264" } })
        expect(autoPlaysOriginal(s)).toBe(true)
        expect(steppedDown(s, "auto")).toBe(false)
        expect(chosenQuality(s, "auto")).toBe("auto")
        expect(qualityLabel("auto", "Original", s)).toBe("Auto (Original)")
        expect(qualityLabel("auto", null, s)).toBe("Auto (Original)")
        expect(qualityMenuOptions(s, "auto", null)[0]).toEqual({ value: "auto", label: "Auto (Original)" })
        expect(autoPlaysOriginal(session({ quality: "auto", path: "audio" }))).toBe(true)
    })

    it("not once Auto converts, nor for the original picked by the person", () => {
        expect(autoPlaysOriginal(session())).toBe(false)
        expect(autoPlaysOriginal(session({ quality: "original", path: "remux" }))).toBe(false)
        expect(autoPlaysOriginal(null)).toBe(false)
        expect(qualityLabel("auto", "720p", session())).toBe("Auto (720p)")
    })
})

describe("notices: the server played the original instead", () => {
    it("Auto with no free conversion slot plays the original; the menu still says Auto", () => {
        const s = session({ quality: "original", path: "remux", notice: NOTICE_BUSY })
        expect(steppedDown(s, "auto")).toBe(true)
        expect(chosenQuality(s, "auto")).toBe("auto")
        expect(qualityLabel("auto", "720p", s)).toBe("Auto (Original)")
        expect(qualityMenuOptions(s, "auto", null)[0].label).toBe("Auto (Original)")
    })

    it("a lower quality when the server is too hot", () => {
        const s = session({ quality: "original", notice: NOTICE_HOT })
        expect(steppedDown(s, "720p")).toBe(true)
        expect(chosenQuality(s, "720p")).toBe("720p")
    })

    it("Original asked for, or a converted answer, isn't a step down", () => {
        expect(steppedDown(session({ quality: "original", notice: NOTICE_BUSY }), "original")).toBe(false)
        expect(steppedDown(session({ quality: "auto" }), "auto")).toBe(false)
        expect(chosenQuality(session({ quality: "720p" }), "auto")).toBe("720p")
    })
})

describe("on Auto, moving to a converted tier when a slot frees", () => {
    const busy = session({ quality: "original", notice: NOTICE_BUSY })
    const free = { ready: true, tooHot: false, running: 1, maxSimultaneousConversions: 2 }

    it("asks again only when the server has a free slot and isn't too hot", () => {
        expect(shouldRetryAuto(busy, "auto", free)).toBe(true)
        expect(shouldRetryAuto(busy, "auto", { ...free, running: 2 })).toBe(false)
        expect(shouldRetryAuto(busy, "auto", { ...free, tooHot: true })).toBe(false)
        expect(shouldRetryAuto(busy, "auto", { ...free, ready: false })).toBe(false)
        expect(shouldRetryAuto(busy, "auto", null)).toBe(false)
    })

    it("only on Auto, and only when it stepped down", () => {
        expect(shouldRetryAuto(busy, "720p", free)).toBe(false)
        expect(shouldRetryAuto(session(), "auto", free)).toBe(false)
    })
})

describe("addresses", () => {
    it("reads the tier from a playlist address", () => {
        expect(tierFromPlaylistUrl("http://h/api/v1/playback/hls/s1/720p/index.m3u8?token=x")).toBe("720p")
        expect(tierFromPlaylistUrl("./1080p/index.m3u8")).toBe("1080p")
        expect(tierFromPlaylistUrl("./original/index.m3u8?token=x")).toBe("Original")
        expect(tierFromPlaylistUrl("./audio/1/index.m3u8")).toBeNull()
        expect(tierFromPlaylistUrl(undefined)).toBeNull()
    })

    it("recognises a playback session's watch event", () => {
        expect(isPlaybackSessionWatch({ mimeType: "application/vnd.apple.mpegurl", streamUrl: "{{SERVER_URL}}/api/v1/playback/hls/s1/master.m3u8?token=t" })).toBe(true)
        expect(isPlaybackSessionWatch({ mimeType: "video/x-matroska", streamUrl: "{{SERVER_URL}}/api/v1/directstream/stream?id=1" })).toBe(false)
        expect(isPlaybackSessionWatch({ mimeType: "application/vnd.apple.mpegurl", streamUrl: "https://example.org/x.m3u8" })).toBe(false)
    })

    it("makes the session's link absolute for the player", () => {
        expect(sessionStreamUrl("/api/v1/playback/hls/s1/master.m3u8?token=t")).toBe("{{SERVER_URL}}/api/v1/playback/hls/s1/master.m3u8?token=t")
        expect(sessionStreamUrl("{{SERVER_URL}}/x")).toBe("{{SERVER_URL}}/x")
    })
})

describe("the person's choice is remembered by this browser, per place", () => {
    it("saves and reads back a known quality only", () => {
        const storage = new MemoryStorage()
        expect(loadChosenQuality(storage, "home")).toBeNull()
        saveChosenQuality(storage, "home", "720p")
        expect(loadChosenQuality(storage, "home")).toBe("720p")
        expect(loadChosenQuality(storage, "away")).toBeNull()
        storage.setItem(QUALITY_STORAGE_KEYS.home, "4k")
        expect(loadChosenQuality(storage, "home")).toBeNull()
        expect(loadChosenQuality(null, "home")).toBeNull()
    })

    it("a start sends the picks of both places (the server uses the one for where the device is)", () => {
        const storage = new MemoryStorage()
        expect(chosenQualities(storage)).toEqual({})
        saveChosenQuality(storage, "home", "original")
        expect(chosenQualities(storage)).toEqual({ home: "original" })
        saveChosenQuality(storage, "away", "480p")
        expect(chosenQualities(storage)).toEqual({ home: "original", away: "480p" })
    })

    it("a storage that throws (private window) is ignored", () => {
        const throwing = { getItem: () => { throw new Error("denied") }, setItem: () => { throw new Error("denied") } }
        expect(loadChosenQuality(throwing, "away")).toBeNull()
        expect(() => saveChosenQuality(throwing, "away", "auto")).not.toThrow()
    })
})

describe("an answer older than the player's decision is ignored", () => {
    it("reads the link's revision", () => {
        expect(playUrlRevision("/api/v1/playback/hls/s1/master.m3u8?token=t&r=3")).toBe(3)
        expect(playUrlRevision("/api/v1/playback/hls/s1/master.m3u8?r=12&token=t")).toBe(12)
        expect(playUrlRevision("/api/v1/playback/hls/s1/master.m3u8?token=t")).toBe(-1)
    })

    it("a 30 s check sent before a quality change and answered after it doesn't undo it", () => {
        const afterPatch = { playUrl: "/x/master.m3u8?token=b&r=2" }
        expect(isOlderDecision({ playUrl: "/x/master.m3u8?token=a&r=1" }, afterPatch)).toBe(true)
        expect(isOlderDecision({ playUrl: "/x/master.m3u8?token=c&r=2" }, afterPatch)).toBe(false)
        expect(isOlderDecision({ playUrl: "/x/master.m3u8?token=d&r=3" }, afterPatch)).toBe(false)
    })
})

describe("reloading after a quality change", () => {
    const current = "{{SERVER_URL}}/api/v1/playback/hls/s1/master.m3u8?token=a&r=1"

    it("reloads when the link changed", () => {
        expect(shouldReloadAfterChange(false, session({ quality: "720p", playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=b&r=2" }), "720p", current)).toBe(true)
        expect(shouldReloadAfterChange(false, session({ quality: "720p", playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=a&r=1" }), "720p", current)).toBe(false)
        // A fresh token with the same revision is the same session: no reload (step 13 review).
        expect(shouldReloadAfterChange(false, session({ quality: "720p", playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=z&r=1" }), "720p", current)).toBe(false)
    })

    it("not when Auto's automatic retry got the same step-down back", () => {
        const stillBusy = session({ quality: "original", notice: NOTICE_BUSY, playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=b&r=2" })
        expect(shouldReloadAfterChange(true, stillBusy, "auto", current)).toBe(false)
        // The person asking for Auto still reloads to the new link.
        expect(shouldReloadAfterChange(false, stillBusy, "auto", current)).toBe(true)
        // A retry that got a converted tier reloads.
        expect(shouldReloadAfterChange(true, session({ quality: "auto", playUrl: "/api/v1/playback/hls/s1/master.m3u8?token=c&r=2" }), "auto", current)).toBe(true)
    })
})

describe("hls.js's buffer for a playback session", () => {
    it("stays near a minute (it buffered minutes of 480p, and the server converted them)", () => {
        expect(hlsBufferConfig("{{SERVER_URL}}/api/v1/playback/hls/s1/master.m3u8?token=t&r=0")).toEqual({ maxBufferLength: 30, maxMaxBufferLength: 60 })
        expect(hlsBufferConfig("/api/v1/mediastream/transcode/master.m3u8")).toEqual({})
        expect(hlsBufferConfig(undefined)).toEqual({})
    })
})
