import { describe, expect, it } from "vitest"
import {
    autoCompletionDue,
    completionLogReason,
    completionPoint,
    episodeHasEye,
    hasReachedCompletion,
    offerMarkOnNextEpisode,
    type PlaybackMarkState,
    playerEyeProgress,
    trustedEndingStart,
    unmarkMayBeOvertaken,
    unmarkResendDelays,
    unmarkResendNeeded,
    watchedEyeToggle,
} from "./mark-watched"

const DURATION = 1400 // 23:20

describe("when an episode counts as watched", () => {
    it("is 85 % without an ending", () => {
        expect(completionPoint(DURATION, null)).toBeCloseTo(1190)
        expect(hasReachedCompletion(1189, DURATION, null)).toBe(false)
        expect(hasReachedCompletion(1190, DURATION, null)).toBe(true)
    })

    it("is the start of the credits when they start before 85 %", () => {
        // A long ending that starts at 78 %.
        expect(completionPoint(DURATION, 1100)).toBe(1100)
        expect(hasReachedCompletion(1099, DURATION, 1100)).toBe(false)
        expect(hasReachedCompletion(1100, DURATION, 1100)).toBe(true)
        expect(completionLogReason(1100, DURATION, 1100)).toBe("credits reached at 1100 s (79%)")
    })

    it("is 85 % when the credits start later", () => {
        expect(completionPoint(DURATION, 1300)).toBeCloseTo(1190)
        expect(completionLogReason(1190, DURATION, 1300)).toBe("85% reached at 1190 s")
    })

    it("never trusts an ending before 70 % or at the end of the file", () => {
        expect(trustedEndingStart(DURATION, 600)).toBeNull()
        expect(trustedEndingStart(DURATION, DURATION)).toBeNull()
        expect(trustedEndingStart(DURATION, 980)).toBe(980)
        // A recap chapter named "ending" at 40 % doesn't mark the episode at 40 %.
        expect(hasReachedCompletion(700, DURATION, 560)).toBe(false)
    })

    it("is never reached without a duration", () => {
        expect(hasReachedCompletion(100, 0, null)).toBe(false)
        expect(hasReachedCompletion(100, Number.NaN, null)).toBe(false)
        expect(hasReachedCompletion(100, Number.POSITIVE_INFINITY, null)).toBe(false)
    })

    it("saves once, and never after the user's own choice", () => {
        const base = { currentTime: 1200, duration: DURATION, endingStart: null }
        expect(autoCompletionDue({ ...base, alreadyRequested: false, choice: "none" })).toBe(true)
        expect(autoCompletionDue({ ...base, alreadyRequested: true, choice: "none" })).toBe(false)
        expect(autoCompletionDue({ ...base, alreadyRequested: false, choice: "marked" })).toBe(false)
        expect(autoCompletionDue({ ...base, alreadyRequested: false, choice: "unmarked" })).toBe(false)
        // Leaving at 79 % before both points saves nothing.
        expect(autoCompletionDue({ ...base, currentTime: 1106, alreadyRequested: false, choice: "none" })).toBe(false)
    })
})

describe("Mark as watched and continue", () => {
    const state = (over: Partial<PlaybackMarkState> = {}): PlaybackMarkState => ({
        currentTime: 600,
        duration: DURATION,
        endingStart: null,
        completion: "idle",
        listProgress: 4,
        episodeNumber: 5,
        markable: true,
        ...over,
    })

    it("is offered before the credits and 85 %, while more than 90 s and 8 % are left", () => {
        expect(offerMarkOnNextEpisode(state())).toBe(true)
    })

    it("is not offered near the end or once the episode is watched or being saved", () => {
        expect(offerMarkOnNextEpisode(state({ currentTime: 1200 }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ currentTime: 1100, endingStart: 1050 }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ currentTime: DURATION - 60 }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ completion: "pending" }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ completion: "saved" }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ listProgress: 5 }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ markable: false }))).toBe(false)
        expect(offerMarkOnNextEpisode(state({ duration: 0 }))).toBe(false)
    })

    it("is offered again after a failed save", () => {
        expect(offerMarkOnNextEpisode(state({ completion: "failed" }))).toBe(true)
    })
})

describe("the eye", () => {
    it("marks an unwatched episode watched, saying when earlier episodes change too", () => {
        expect(watchedEyeToggle(5, 4)).toEqual({ watched: false, nextProgress: 5, label: "Mark episode 5 as watched", toast: null })
        expect(watchedEyeToggle(8, 4)).toMatchObject({ watched: false, nextProgress: 8, toast: "Marked 5–8 as watched" })
        expect(watchedEyeToggle(7, 0)).toMatchObject({ nextProgress: 7, toast: "Marked 1–7 as watched" })
        expect(watchedEyeToggle(1, null)).toMatchObject({ nextProgress: 1, toast: null })
    })

    it("marks a watched episode unwatched (progress N - 1), saying when later ones change too", () => {
        expect(watchedEyeToggle(5, 5)).toEqual({ watched: true, nextProgress: 4, label: "Mark episode 5 as unwatched", toast: null })
        expect(watchedEyeToggle(7, 12)).toMatchObject({ watched: true, nextProgress: 6, toast: "Episode 7 and later marked unwatched (progress 6)" })
        expect(watchedEyeToggle(1, 1)).toMatchObject({ nextProgress: 0 })
    })

    it("in the player counts the automatic save once it is under way, unless the user unmarked", () => {
        expect(playerEyeProgress(4, 5, "idle", "none")).toBe(4)
        expect(playerEyeProgress(4, 5, "pending", "none")).toBe(5)
        expect(playerEyeProgress(4, 5, "saved", "none")).toBe(5)
        expect(playerEyeProgress(4, 5, "saved", "unmarked")).toBe(4)
        expect(playerEyeProgress(9, 5, "idle", "none")).toBe(9)
        expect(playerEyeProgress(null, 5, "failed", "none")).toBe(0)
    })

    it("is shown for main episodes of a tracked anime only", () => {
        expect(episodeHasEye({ mediaId: 21, progressNumber: 3, type: "main" })).toBe(true)
        expect(episodeHasEye({ mediaId: 21, progressNumber: 3 })).toBe(true)
        expect(episodeHasEye({ mediaId: 21, progressNumber: 3, type: "special" })).toBe(false)
        expect(episodeHasEye({ mediaId: 21, progressNumber: 3, type: "nc" })).toBe(false)
        expect(episodeHasEye({ mediaId: 0, progressNumber: 3 })).toBe(false)
        expect(episodeHasEye({ mediaId: 21, progressNumber: 0 })).toBe(false)
    })
})

describe("an unmark right after the completion", () => {
    it("is sent again when the server may still be saving the completion it just heard", () => {
        expect(unmarkMayBeOvertaken(null, 1_000_000)).toBe(false)
        expect(unmarkMayBeOvertaken(1_000_000, 1_000_000 + 2_000)).toBe(true)
        expect(unmarkMayBeOvertaken(1_000_000, 1_000_000 + 15_000)).toBe(false)
    })
})

describe("sending an unmark again", () => {
    it("goes 3 s later and after the end of the 15 s window", () => {
        expect(unmarkResendDelays(null, 1_000_000)).toEqual([])
        expect(unmarkResendDelays(1_000_000, 1_000_000 + 2_000)).toEqual([3_000, 14_000])
        expect(unmarkResendDelays(1_000_000, 1_000_000 + 13_000)).toEqual([3_000])
        expect(unmarkResendDelays(1_000_000, 1_000_000 + 20_000)).toEqual([])
    })
})

describe("the delayed resend of an unmark", () => {
    it("only fixes the list when it shows the unmarked episode watched again", () => {
        expect(unmarkResendNeeded(5, 5)).toBe(true)
        // Someone moved it ahead (maybe on another device): left alone.
        expect(unmarkResendNeeded(9, 5)).toBe(false)
        // Already unmarked, or lower: nothing to do.
        expect(unmarkResendNeeded(4, 5)).toBe(false)
        expect(unmarkResendNeeded(2, 5)).toBe(false)
        expect(unmarkResendNeeded(null, 5)).toBe(false)
    })
})
