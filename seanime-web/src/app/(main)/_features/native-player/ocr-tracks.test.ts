import type { Playback_OCRTrack } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { ocrTracksToAdd, readyOcrTrackIds } from "./ocr-tracks"

const srt = "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n"
function track(id: string, state: string, content = srt): Playback_OCRTrack {
    return { id, track: Number(id.slice(4)), language: "eng", name: "English (OCR, automatic)", kind: "text", automatic: true, state, content }
}

describe("the OCR tracks added to the player", () => {
    it("adds a ready track with its text, as an SRT track named for what it is", () => {
        expect(ocrTracksToAdd([track("ocr-3", "ready")], new Set())).toEqual([
            { index: 0, label: "English (OCR, automatic)", language: "eng", type: "srt", content: srt },
        ])
        expect(readyOcrTrackIds([track("ocr-3", "ready")], new Set())).toEqual(["ocr-3"])
    })

    it("not one still working, failed, empty, or already added", () => {
        expect(ocrTracksToAdd([track("ocr-3", "working"), track("ocr-4", "failed"), track("ocr-5", "ready", "")], new Set())).toEqual([])
        expect(ocrTracksToAdd([track("ocr-3", "ready")], new Set(["ocr-3"]))).toEqual([])
        expect(ocrTracksToAdd(undefined, new Set())).toEqual([])
    })
})
