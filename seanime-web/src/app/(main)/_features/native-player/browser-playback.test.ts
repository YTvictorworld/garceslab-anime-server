import { describe, expect, it } from "vitest"
import headers from "./__fixtures__/release-headers.json"
import {
    ADVICE_EXTERNAL,
    ADVICE_TV,
    type BrowserMediaEnv,
    checkBrowserPlayback,
    describeAudioTrack,
    describeVideoTrack,
    playbackErrorMessage,
    type ReleaseHeader,
    sanitizeServerError,
} from "./browser-playback"

// The headers the server sends for the generated test videos
// (scripts/fixtures/make-transcode-fixtures.sh, kept up to date by the Go test
// internal/modules/playback/infrastructure/matroska/fixtures_test.go).
const fixtures = headers as unknown as Record<string, ReleaseHeader>

function header(name: string): ReleaseHeader {
    const h = fixtures[name]
    if (!h) throw new Error(`no fixture ${name}`)
    return h
}

type Support = {
    isChromium: boolean
    // Codecs the browser decodes inside Matroska, when it opens Matroska itself (it then answers
    // "maybe" for video/x-matroska). Codec strings, or a prefix ending with "*".
    matroska?: { video: string[], audio: string[] }
    // Codecs it decodes in MP4/WebM.
    video: string[]
    audio: string[]
    // Audio codecs it decodes with more than two channels (MediaCapabilities).
    multichannel?: string[]
    capabilities?: boolean
    audioTracks?: boolean
}

function codecOf(type: string): string {
    const m = type.match(/codecs="([^"]+)"/)
    if (m) return m[1]
    if (type === "audio/flac") return "flac"
    if (type === "audio/mpeg") return "mp3"
    return ""
}

function matches(list: string[], codec: string): boolean {
    return list.some(c => c.endsWith("*") ? codec.startsWith(c.slice(0, -1)) : c === codec)
}

// A fake browser answering canPlayType and MediaCapabilities like the real ones measured below.
function fakeBrowser(s: Support): BrowserMediaEnv {
    const canPlayType = (type: string) => {
        if (type === "video/x-matroska" || type === "video/matroska") return s.matroska ? "maybe" as const : "" as const
        if (type === "video/mp4" || type === "video/webm") return "maybe" as const
        const codec = codecOf(type)
        if (type.includes("matroska")) {
            if (!s.matroska || !codec) return "" as const
            return matches(s.matroska.video, codec) || matches(s.matroska.audio, codec) ? "probably" as const : "" as const
        }
        if (!codec) return "" as const
        if (type.startsWith("video/")) return matches(s.video, codec) ? "probably" as const : "" as const
        return matches(s.audio, codec) ? "probably" as const : "" as const
    }
    return {
        canPlayType,
        isChromium: s.isChromium,
        canSwitchAudioTracks: !!s.audioTracks,
        decodingInfo: s.capabilities === false ? undefined : async (config) => {
            if (config.video) return { supported: canPlayType(config.video.contentType) === "probably" }
            if (config.audio) {
                const codec = codecOf(config.audio.contentType)
                const ok = canPlayType(config.audio.contentType) === "probably"
                const channels = Number(config.audio.channels ?? 2)
                return { supported: ok && (channels <= 2 || matches(s.multichannel ?? [], codec)) }
            }
            return { supported: false }
        },
    }
}

// Chrome 155 on Linux without HEVC hardware, as measured with the generated test videos: it opens
// Matroska itself and decodes H.264 up to High 10 in software; no HEVC, AC-3, E-AC-3, DTS, TrueHD.
const chrome = fakeBrowser({
    isChromium: true,
    matroska: { video: ["avc1.*", "vp09.00.40.08", "av01.0.08M.08"], audio: ["mp4a.40.2", "opus", "flac", "vorbis", "mp3"] },
    video: ["avc1.*", "vp09.00.40.08", "av01.0.08M.08"],
    audio: ["mp4a.40.2", "opus", "flac", "mp3", "vorbis"],
    multichannel: ["mp4a.40.2", "opus", "flac", "vorbis"],
})

// Firefox 158 on Linux, as measured: Matroska with H.264 8-bit and HEVC (system decoders), AAC
// and Opus; no Hi10p, and no FLAC inside Matroska (it plays FLAC in MP4: the MP4 answer would lie).
const firefox = fakeBrowser({
    isChromium: false,
    matroska: { video: ["avc1.42*", "avc1.4D*", "avc1.64*", "hvc1.*"], audio: ["mp4a.40.2", "opus", "vorbis", "mp3"] },
    video: ["avc1.42*", "avc1.4D*", "avc1.64*", "hvc1.*"],
    audio: ["mp4a.40.2", "opus", "flac", "mp3", "vorbis"],
    multichannel: ["mp4a.40.2", "opus", "flac"],
})

// An older Chromium that doesn't say it opens Matroska (but does, through its WebM reader), here
// without Hi10p.
const olderChromium = fakeBrowser({
    isChromium: true,
    video: ["avc1.42*", "avc1.4D*", "avc1.64*", "vp09.00.40.08", "av01.0.08M.08"],
    audio: ["mp4a.40.2", "opus", "flac", "mp3", "vorbis"],
    multichannel: ["mp4a.40.2", "opus", "flac", "vorbis"],
})

// Edge on Windows with the HEVC and Dolby extensions (not measured here: Microsoft documents them).
const edgeWindows = fakeBrowser({
    isChromium: true,
    matroska: { video: ["avc1.*", "hvc1.*"], audio: ["mp4a.40.2", "opus", "flac", "ac-3", "ec-3"] },
    video: ["avc1.*", "hvc1.*"],
    audio: ["mp4a.40.2", "opus", "flac", "mp3", "ac-3", "ec-3"],
    multichannel: ["mp4a.40.2", "opus", "flac", "ac-3", "ec-3"],
})

// Safari: no Matroska.
const safari = fakeBrowser({
    isChromium: false,
    video: ["avc1.*", "hvc1.*"],
    audio: ["mp4a.40.2", "flac", "ac-3", "ec-3", "mp3"],
    audioTracks: true,
})

describe("describeVideoTrack / describeAudioTrack from the real headers", () => {
    it("reads the H.264 profile from the codec data, as the server's JSON sends it", () => {
        const h264 = describeVideoTrack(header("h264-aac.mkv").mkvMetadata!.videoTracks![0])
        expect(h264.codec).toMatch(/^avc1\.64/)
        expect(h264.label).toBe("H.264 High")
        expect(h264.tvPlays).toBe(true)

        const hi10p = describeVideoTrack(header("hi10p-flac51.mkv").mkvMetadata!.videoTracks![0])
        expect(hi10p.codec).toMatch(/^avc1\.6E/)
        expect(hi10p.label).toBe("H.264 High 10 (Hi10p)")
        expect(hi10p.tvPlays).toBe(false)
    })

    it("reads HEVC Main 10", () => {
        const hevc = describeVideoTrack(header("hevc10-opus.mkv").mkvMetadata!.videoTracks![0])
        expect(hevc.codec).toMatch(/^hvc1\.2\.4\.L\d+\.90$/)
        expect(hevc.label).toBe("HEVC 10-bit")
    })

    it("falls back to H.264 High when the codec data is unreadable", () => {
        const d = describeVideoTrack({ codecID: "V_MPEG4/ISO/AVC", codecPrivate: "��" } as any)
        expect(d.codec).toBe("avc1.640028")
    })

    it("names the audio codecs and channels", () => {
        const labels = Object.fromEntries(["h264-ac3.mkv", "h264-eac3.mkv", "h264-dts.mkv", "h264-truehd.mkv", "h264-flac51.mkv", "hevc10-opus.mkv"]
            .map(n => [n, describeAudioTrack(header(n).mkvMetadata!.audioTracks![0]).label]))
        expect(labels).toEqual({
            "h264-ac3.mkv": "Dolby Digital (AC-3) 5.1",
            "h264-eac3.mkv": "Dolby Digital Plus (E-AC-3) 5.1",
            "h264-dts.mkv": "DTS 5.1",
            "h264-truehd.mkv": "Dolby TrueHD 5.1",
            "h264-flac51.mkv": "FLAC 5.1",
            "hevc10-opus.mkv": "Opus",
        })
    })
})

describe("checkBrowserPlayback", () => {
    const always = ["h264-aac.mkv", "h264-aac.mp4", "h264-aac-pgs.mkv", "h264-aac-no-cues.mkv", "h264-aac-sparse-cues.mkv", "h264-aac-cut.mkv", "h264-dual-audio.mkv"]

    it("Chrome plays H.264 (Hi10p too) with AAC, Opus or FLAC, with any subtitles or seek index", async () => {
        for (const name of [...always, "h264-flac51.mkv", "hi10p-flac51.mkv"]) {
            const v = await checkBrowserPlayback(header(name), chrome)
            expect(v.playable, name).toBe(true)
        }
    })

    it("Chrome without HEVC refuses HEVC and suggests the TV", async () => {
        const v = await checkBrowserPlayback(header("hevc10-opus.mkv"), chrome)
        expect(v).toEqual({
            playable: false,
            reason: "video",
            message: `This browser can't play this release's video (HEVC 10-bit). ${ADVICE_TV}`,
        })
    })

    it("refuses AC-3 and E-AC-3 (the TV plays them) and DTS and TrueHD (it doesn't), instead of playing without sound", async () => {
        const cases: Record<string, string> = {
            "h264-ac3.mkv": `This browser can't play this release's audio (Dolby Digital (AC-3) 5.1). ${ADVICE_TV}`,
            "h264-eac3.mkv": `This browser can't play this release's audio (Dolby Digital Plus (E-AC-3) 5.1). ${ADVICE_TV}`,
            "h264-dts.mkv": `This browser can't play this release's audio (DTS 5.1). ${ADVICE_EXTERNAL}`,
            "h264-truehd.mkv": `This browser can't play this release's audio (Dolby TrueHD 5.1). ${ADVICE_EXTERNAL}`,
        }
        for (const env of [chrome, firefox, olderChromium]) {
            for (const [name, message] of Object.entries(cases)) {
                const v = await checkBrowserPlayback(header(name), env)
                expect(v, name).toEqual({ playable: false, reason: "audio", message })
            }
        }
    })

    it("plays a release when one of its audio tracks decodes: the first one, as Chrome does", async () => {
        const v = await checkBrowserPlayback(header("h264-dual-audio.mkv"), chrome)
        expect(v).toEqual({ playable: true, unplayableAudioTracks: [3], mainAudioTrack: 2, canSwitchAudioTracks: false })
    })

    it("says so when the first audio track can't play and the browser plays the next one (measured in Chrome and Firefox)", async () => {
        // Both browsers played the second track (AAC, 1 kHz) of this file, not the DTS one.
        for (const env of [chrome, firefox, olderChromium]) {
            expect(await checkBrowserPlayback(header("h264-dts-then-aac.mkv"), env)).toEqual({
                playable: true,
                unplayableAudioTracks: [2],
                mainAudioTrack: 3,
                canSwitchAudioTracks: false,
                audioNotice: "This browser can't play this release's first audio track, English (DTS 5.1), so it plays the Japanese (AAC) track instead.",
            })
        }
        // No notice when the first track plays.
        expect(await checkBrowserPlayback(header("h264-dual-audio.mkv"), chrome)).not.toHaveProperty("audioNotice")
    })

    it("Firefox plays H.264 8-bit and HEVC in MKV, refuses Hi10p, and refuses FLAC inside MKV", async () => {
        for (const name of [...always, "hevc10-opus.mkv"]) {
            expect((await checkBrowserPlayback(header(name), firefox)).playable, name).toBe(true)
        }
        expect(await checkBrowserPlayback(header("hi10p-flac51.mkv"), firefox)).toEqual({
            playable: false,
            reason: "video",
            message: `This browser can't play this release's video (H.264 High 10 (Hi10p)). ${ADVICE_EXTERNAL}`,
        })
        expect(await checkBrowserPlayback(header("h264-flac51.mkv"), firefox)).toEqual({
            playable: false,
            reason: "audio",
            message: `This browser can't play this release's audio (FLAC 5.1). ${ADVICE_EXTERNAL}`,
        })
    })

    it("an older Chromium that doesn't say it opens MKV is asked about MP4 and WebM", async () => {
        for (const name of [...always, "h264-flac51.mkv"]) {
            expect((await checkBrowserPlayback(header(name), olderChromium)).playable, name).toBe(true)
        }
        expect(await checkBrowserPlayback(header("hi10p-flac51.mkv"), olderChromium)).toMatchObject({ playable: false, reason: "video" })
    })

    it("Edge on Windows with the extensions plays HEVC, AC-3 and E-AC-3, not DTS", async () => {
        for (const name of ["hevc10-opus.mkv", "h264-ac3.mkv", "h264-eac3.mkv"]) {
            expect((await checkBrowserPlayback(header(name), edgeWindows)).playable, name).toBe(true)
        }
        expect((await checkBrowserPlayback(header("h264-dts.mkv"), edgeWindows)).playable).toBe(false)
        expect(await checkBrowserPlayback(header("h264-dual-audio.mkv"), edgeWindows)).toEqual({
            playable: true, unplayableAudioTracks: [], mainAudioTrack: 2, canSwitchAudioTracks: false,
        })
    })

    it("Safari plays MP4 and explains that it can't open MKV", async () => {
        expect(await checkBrowserPlayback(header("h264-aac.mp4"), safari)).toEqual({
            playable: true, unplayableAudioTracks: [], mainAudioTrack: null, canSwitchAudioTracks: true,
        })
        expect(await checkBrowserPlayback(header("h264-aac.mkv"), safari)).toEqual({
            playable: false,
            reason: "container",
            message: `This browser can't open this release's file type (MKV). Try Chrome or Edge. ${ADVICE_TV}`,
        })
    })

    it("without MediaCapabilities, canPlayType alone decides (multichannel FLAC is downmixed)", async () => {
        const old = fakeBrowser({ isChromium: true, video: ["avc1.64*"], audio: ["mp4a.40.2", "flac"], capabilities: false })
        expect((await checkBrowserPlayback(header("h264-flac51.mkv"), old)).playable).toBe(true)
        expect((await checkBrowserPlayback(header("h264-dts.mkv"), old)).playable).toBe(false)
    })

    it("refuses a file type the browser can't open at all", async () => {
        const v = await checkBrowserPlayback({ mimeType: "video/x-msvideo" }, {
            canPlayType: () => "", isChromium: true, canSwitchAudioTracks: false,
        })
        expect(v).toMatchObject({ playable: false, reason: "container" })
    })

    it("never names the debrid service or shows a link in its messages", async () => {
        for (const name of Object.keys(fixtures)) {
            for (const env of [chrome, firefox, olderChromium, edgeWindows, safari]) {
                const v = await checkBrowserPlayback(header(name), env)
                if (v.playable) continue
                expect(v.message).not.toMatch(/torbox|debrid|premiumize|http|\{\{/i)
            }
        }
    })
})

describe("messages after the check", () => {
    it("turns media element errors into plain words", () => {
        expect(playbackErrorMessage(4)).toBe(`This browser can't play this release's video/audio. ${ADVICE_TV}`)
        expect(playbackErrorMessage(3)).toBe(playbackErrorMessage(4))
        expect(playbackErrorMessage(2)).toMatch(/connection/)
        expect(playbackErrorMessage(undefined)).toMatch(/Try again/)
    })

    it("removes links and debrid service names from server errors", () => {
        const raw = "torbox: Get \"https://store-031.weur.tb-cdn.st/dl/abc?token=FAKETOKEN\": EOF; also {{SERVER_URL}}/api/v1/directstream/stream?id=1&token=x and Real-Debrid"
        const safe = sanitizeServerError(raw)
        expect(safe).not.toMatch(/FAKETOKEN|https?:|tb-cdn|SERVER_URL|torbox|real-debrid/i)
        expect(safe).toContain("the streaming service")
        expect(sanitizeServerError(null)).toBe("")
        // A coded error whose detail quotes a debrid link (the reviewer's sample) is scrubbed too.
        const leaky = sanitizeServerError("DEBRID_ERROR: Get https://store-031.weur.tb-cdn.st/dl?token=FAKETOKEN failed")
        expect(leaky).toBe("Get [link] failed")
        expect(leaky).not.toMatch(/FAKETOKEN|https?:|tb-cdn|debrid/i)
        // Coded errors in plain words, never "CODE: …".
        expect(sanitizeServerError("STREAM_START_SUPERSEDED: a newer start on this device replaced this one"))
            .toBe("You started another episode on this device, so this one was stopped.")
    })
})
