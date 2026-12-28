import { describe, expect, it } from "vitest"
import { directQualityChange, directQualityOptions, directStallAction, sourceKbps, videoSize } from "./direct-quality"

describe("the quality menu during direct play", () => {
    it("Auto, Original with its bitrate, and the tiers the video allows", () => {
        expect(directQualityOptions({ width: 1920, height: 1080 }, 8800)).toEqual([
            { value: "auto", label: "Auto" },
            { value: "original", label: "Original", moreInfo: "about 9 Mbps" },
            { value: "1080p", label: "1080p" },
            { value: "720p", label: "720p" },
            { value: "480p", label: "480p" },
        ])
        expect(directQualityOptions({ width: 1280, height: 720 }, 0).map(o => o.value)).toEqual(["auto", "original", "720p", "480p"])
        expect(directQualityOptions({ width: 1920, height: 800 }, 0).map(o => o.value), "a wide 1080p release still offers 1080p").toContain("1080p")
        expect(directQualityOptions({ width: 640, height: 360 }, 0)).toEqual([{ value: "original", label: "Original" }])
        expect(directQualityOptions({ width: 0, height: 0 }, 0).map(o => o.value)).toEqual(["auto", "original", "1080p", "720p", "480p"])
    })

    it("picking Original changes nothing, anything else restarts with it", () => {
        expect(directQualityChange("original")).toBeNull()
        expect(directQualityChange("720p")).toEqual({ quality: "720p" })
        expect(directQualityChange("auto")).toEqual({ quality: "auto" })
    })

    it("reads the video's size and the file's bitrate", () => {
        expect(videoSize({ videoTracks: [{ video: { PixelWidth: 1920, PixelHeight: 1080 } } as never] })).toEqual({ width: 1920, height: 1080 })
        expect(videoSize(null)).toEqual({ width: 0, height: 0 })
        expect(sourceKbps(1_584_000_000, 1440)).toBe(8800)
        expect(sourceKbps(0, 1440)).toBe(0)
        expect(sourceKbps(1000, 0)).toBe(0)
    })
})

describe("direct play that stalls", () => {
    it("restarts on Auto, converted under the original's bitrate", () => {
        expect(directStallAction(null)).toEqual({ kind: "restart", changes: { quality: "auto", originalStalled: true } })
        expect(directStallAction("auto")).toEqual({ kind: "restart", changes: { quality: "auto", originalStalled: true } })
        expect(directStallAction("720p").kind).toBe("restart")
    })

    it("respects an explicit Original pick on this network: a hint instead", () => {
        expect(directStallAction("original")).toEqual({ kind: "hint" })
    })
})
