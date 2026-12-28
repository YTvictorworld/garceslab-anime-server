import { describe, expect, it } from "vitest"
import {
    type EpisodeProgress,
    episodePositionsWaitMs,
    getEpisodeResumePosition,
    getSavedEpisodeMinutesLeft,
    getSavedEpisodePercent,
    getSavedEpisodePosition,
    type WatchHistory,
} from "./resume-position"

const MEDIA = 21
const row = (episodeNumber: number, positionSec: number, duration = 1398, completed = false): EpisodeProgress => ({
    episodeNumber,
    positionSec,
    duration,
    completed,
    updatedAt: 1_766_000_000,
})

describe("every episode resumes from its own position", () => {
    // Episode 6 left at 11:13 of 23:18, then episode 5 opened for 30 seconds:
    // the watch history now points at episode 5, episode 6 keeps its own row.
    const history: WatchHistory = { [MEDIA]: { mediaId: MEDIA, episodeNumber: 5, currentTime: 30, duration: 1398 } }
    const rows = [row(5, 30), row(6, 673)]

    it("keeps episode 6 at 11:13 after episode 5 was opened", () => {
        expect(getEpisodeResumePosition(history, { mediaId: MEDIA, episodeNumber: 6 }, rows)).toBe(673)
        expect(getSavedEpisodePercent(history, { mediaId: MEDIA, episodeNumber: 6 }, rows)).toBe(48)
        expect(getSavedEpisodeMinutesLeft(history, { mediaId: MEDIA, episodeNumber: 6 }, rows)).toBe(12)
        expect(getEpisodeResumePosition(history, { mediaId: MEDIA, episodeNumber: 5 }, rows)).toBe(30)
    })

    it("was lost with the watch history alone (the old behaviour)", () => {
        expect(getEpisodeResumePosition(history, { mediaId: MEDIA, episodeNumber: 6 }, null)).toBe(0)
    })

    it("falls back to the watch history for an episode without its own row", () => {
        const only = { [MEDIA]: { mediaId: MEDIA, episodeNumber: 3, currentTime: 400, duration: 1400 } }
        expect(getEpisodeResumePosition(only, { mediaId: MEDIA, episodeNumber: 3 }, [])).toBe(400)
    })

    it("borrows the length from the watch history when the row has none", () => {
        const sameEpisode = { [MEDIA]: { mediaId: MEDIA, episodeNumber: 6, currentTime: 600, duration: 1398 } }
        expect(getSavedEpisodePosition(sameEpisode, { mediaId: MEDIA, episodeNumber: 6 }, [row(6, 673, 0)])).toEqual({ positionSec: 673, duration: 1398, watched: false })
        expect(getEpisodeResumePosition(null, { mediaId: MEDIA, episodeNumber: 6 }, [row(6, 673, 0)])).toBe(0)
    })
})

describe("the rules", () => {
    const at = (positionSec: number, completed = false) => [row(1, positionSec, 1400, completed)]
    const src = { mediaId: MEDIA, episodeNumber: 1 }

    it("resumes from 10 s up to 90 %", () => {
        expect(getEpisodeResumePosition(null, src, at(9))).toBe(0)
        expect(getEpisodeResumePosition(null, src, at(10))).toBe(10)
        expect(getEpisodeResumePosition(null, src, at(1259))).toBe(1259)
        expect(getEpisodeResumePosition(null, src, at(1260))).toBe(0)
    })

    it("doesn't seek past the end of the file being played", () => {
        expect(getEpisodeResumePosition(null, src, at(700), 650)).toBe(0)
        expect(getEpisodeResumePosition(null, src, at(700), 1400)).toBe(700)
    })

    it("plays a watched episode from the start and shows no bar", () => {
        expect(getSavedEpisodePosition(null, src, at(1300))?.watched).toBe(true)
        expect(getSavedEpisodePercent(null, src, at(1300))).toBe(0)
        expect(getSavedEpisodePosition(null, src, at(0, true))?.watched).toBe(true)
        expect(getEpisodeResumePosition(null, src, at(5, true))).toBe(0)
    })

    it("resumes a completed episode watched again and left halfway", () => {
        expect(getSavedEpisodePosition(null, src, at(700, true))?.watched).toBe(false)
        expect(getEpisodeResumePosition(null, src, at(700, true))).toBe(700)
    })

    it("shows the card bar from 5 % to 90 %", () => {
        expect(getSavedEpisodePercent(null, src, at(56))).toBe(0)
        expect(getSavedEpisodePercent(null, src, at(70))).toBe(5)
        expect(getSavedEpisodePercent(null, src, at(1260))).toBe(0)
        expect(getSavedEpisodeMinutesLeft(null, src, at(56))).toBe(0)
    })

    it("knows nothing about an episode never opened", () => {
        expect(getSavedEpisodePosition(null, src, [])).toBeNull()
        expect(getSavedEpisodePercent(undefined, src, undefined)).toBe(0)
    })
})

describe("waiting for the episode's own positions", () => {
    it("waits at most 1.5 s, then the watch history decides alone", () => {
        expect(episodePositionsWaitMs(false, 0)).toBe(0)
        expect(episodePositionsWaitMs(true, 0)).toBe(1500)
        expect(episodePositionsWaitMs(true, 1000)).toBe(500)
        expect(episodePositionsWaitMs(true, 5000)).toBe(0)
    })
})
