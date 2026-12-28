import { describe, expect, it } from "vitest"
import { endOfVideoAction, episodeEndingStart, episodeOpeningEnd, upNextAllowed, upNextCountdownFor, upNextCountdownSeconds, upNextStage } from "./up-next"
import { createUpNextCountdown } from "./up-next-countdown"

const D = 1420

describe("when the Up next card comes up", () => {
    it("at the credits when they sit near the end", () => {
        expect(upNextStage({ currentTime: 1299, duration: D, ended: false, outroStart: 1300 })).toBeNull()
        expect(upNextStage({ currentTime: 1300, duration: D, ended: false, outroStart: 1300 })).toBe("early")
    })

    it("in the last 90 seconds without an ending", () => {
        expect(upNextStage({ currentTime: D - 91, duration: D, ended: false })).toBeNull()
        expect(upNextStage({ currentTime: D - 90, duration: D, ended: false })).toBe("early")
    })

    it("ignores an ending far from the end and uses the last 20 seconds at the latest", () => {
        // One Piece style: credits 4 minutes before the end of the file.
        expect(upNextStage({ currentTime: 1200, duration: D, ended: false, outroStart: 1180 })).toBeNull()
        expect(upNextStage({ currentTime: D - 89, duration: D, ended: false, outroStart: 1180 })).toBe("early")
        // An ending at the very end: still up in the last 20 s.
        expect(upNextStage({ currentTime: D - 20, duration: D, ended: false, outroStart: D - 5 })).toBe("early")
    })

    it("never in the first half, during the opening, or after Watch credits until the end", () => {
        expect(upNextStage({ currentTime: 70, duration: 150, ended: false })).toBeNull()
        expect(upNextStage({ currentTime: 130, duration: 150, ended: false, openingEnd: 140 })).toBeNull()
        expect(upNextStage({ currentTime: D - 30, duration: D, ended: false, dismissedEarly: true })).toBeNull()
        expect(upNextStage({ currentTime: D, duration: D, ended: true, dismissedEarly: true })).toBe("end")
        expect(upNextStage({ currentTime: 0, duration: 0, ended: true })).toBeNull()
    })

    it("counts down 15 s before the end and 10 s at the end", () => {
        expect(upNextCountdownSeconds("early")).toBe(15)
        expect(upNextCountdownSeconds("end")).toBe(10)
    })

    it("only with auto next on, a next episode, playing, and not dismissed", () => {
        const ok = { autoNextEnabled: true, canAutoAdvance: true, paused: false, ended: false, isPiPActive: false, triggered: false, dismissedForGood: false }
        expect(upNextAllowed(ok)).toBe(true)
        expect(upNextAllowed({ ...ok, autoNextEnabled: false })).toBe(false)
        expect(upNextAllowed({ ...ok, canAutoAdvance: false })).toBe(false)
        expect(upNextAllowed({ ...ok, paused: true })).toBe(false)
        expect(upNextAllowed({ ...ok, paused: true, ended: true })).toBe(true)
        expect(upNextAllowed({ ...ok, isPiPActive: true })).toBe(false)
        expect(upNextAllowed({ ...ok, triggered: true })).toBe(false)
        expect(upNextAllowed({ ...ok, dismissedForGood: true })).toBe(false)
    })
})

describe("the ending and the opening", () => {
    const chapters = [
        { startTime: 0, endTime: 90, text: "Opening" },
        { startTime: 90, endTime: 500, text: "Part A" },
        { startTime: 500, endTime: 1290, text: "Part B" },
        { startTime: 1290, endTime: 1380, text: "Ending" },
        { startTime: 1380, endTime: D, text: "Preview" },
    ]

    it("come from the chapters first", () => {
        expect(episodeEndingStart(chapters, { interval: { startTime: 1250 } }, D)).toBe(1290)
        expect(episodeOpeningEnd(chapters, { interval: { startTime: 10, endTime: 100 } })).toBe(90)
    })

    it("come from AniSkip otherwise", () => {
        expect(episodeEndingStart([], { interval: { startTime: 1250 } }, D)).toBe(1250)
        expect(episodeOpeningEnd(undefined, { interval: { startTime: 10, endTime: 100 } })).toBe(100)
        expect(episodeEndingStart([], undefined, D)).toBeNull()
    })

    it("ignore an ending chapter in the first half", () => {
        expect(episodeEndingStart([{ startTime: 300, endTime: 400, text: "ED" }], undefined, D)).toBeNull()
    })
})

describe("the countdown", () => {
    function fakeTimers() {
        let pending: { fn: () => void } | null = null
        return {
            timers: {
                setTimeout: (fn: () => void) => (pending = { fn }),
                clearTimeout: () => {
                    pending = null
                },
            },
            tick() {
                const p = pending
                pending = null
                p?.fn()
            },
        }
    }

    it("ticks on its own and plays the latest next episode at zero", () => {
        const { timers, tick } = fakeTimers()
        const countdown = createUpNextCountdown(timers)
        const played: string[] = []
        countdown.setOnDone(() => played.push("old"))
        countdown.start(3)
        expect(countdown.state()).toEqual({ remaining: 3, total: 3 })
        // A re-render swaps the function and starts again: the countdown keeps going.
        countdown.setOnDone(() => played.push("new"))
        countdown.start(3)
        tick()
        expect(countdown.state()).toEqual({ remaining: 2, total: 3 })
        tick()
        tick()
        expect(countdown.state()).toBeNull()
        expect(played).toEqual(["new"])
    })

    it("plays nothing once stopped", () => {
        const { timers, tick } = fakeTimers()
        const countdown = createUpNextCountdown(timers)
        let played = 0
        countdown.setOnDone(() => played++)
        countdown.start(2)
        countdown.stop()
        tick()
        tick()
        expect(played).toBe(0)
        expect(countdown.state()).toBeNull()
    })
})

describe("the end of the video and the Up next card", () => {
    const base = {
        autoNextEnabled: true,
        isWatchPartyParticipant: false,
        isGlobalPlaylistActive: false,
        isNativePlayer: true,
        hasNextEpisode: true,
        isPiPActive: false,
        isMiniPlayer: false,
        triggered: false,
        dismissedForGood: false,
    }

    it("leaves the end to the card when it can run, and plays at once when it can't", () => {
        expect(endOfVideoAction(base)).toBe("card")
        expect(endOfVideoAction({ ...base, isPiPActive: true })).toBe("play-now")
        expect(endOfVideoAction({ ...base, isMiniPlayer: true })).toBe("play-now")
        // No next episode known (or no playlist): the playlist decides, as before.
        expect(endOfVideoAction({ ...base, hasNextEpisode: false })).toBe("play-now")
    })

    it("does nothing more when auto next is off, for a watch party guest, or once the card acted", () => {
        expect(endOfVideoAction({ ...base, autoNextEnabled: false })).toBe("none")
        expect(endOfVideoAction({ ...base, isWatchPartyParticipant: true })).toBe("none")
        expect(endOfVideoAction({ ...base, triggered: true })).toBe("none")
        expect(endOfVideoAction({ ...base, dismissedForGood: true })).toBe("none")
    })

    it("keeps global playlists as they were", () => {
        expect(endOfVideoAction({ ...base, isGlobalPlaylistActive: true })).toBe("none")
        expect(endOfVideoAction({ ...base, isGlobalPlaylistActive: true, isNativePlayer: false })).toBe("play-now")
    })

    it("says card exactly when the card's countdown can run at the end", () => {
        // Every combination: the end of the video never both waits for a card that can't run, nor plays twice.
        const flags = ["autoNextEnabled", "isWatchPartyParticipant", "isGlobalPlaylistActive", "hasNextEpisode", "isPiPActive", "isMiniPlayer", "triggered", "dismissedForGood"] as const
        for (let mask = 0; mask < 1 << flags.length; mask++) {
            const o = { ...base }
            flags.forEach((flag, i) => {
                o[flag] = !!(mask & (1 << i))
            })
            const cardRuns = upNextAllowed({
                autoNextEnabled: o.autoNextEnabled,
                // The card's own canAutoAdvance (video-core-up-next.tsx).
                canAutoAdvance: o.hasNextEpisode && !o.isGlobalPlaylistActive && !o.isWatchPartyParticipant,
                paused: true,
                ended: true,
                isPiPActive: o.isPiPActive,
                isMiniPlayer: o.isMiniPlayer,
                triggered: o.triggered,
                dismissedForGood: o.dismissedForGood,
            }) && upNextStage({ currentTime: D, duration: D, ended: true }) !== null
            expect(endOfVideoAction(o) === "card", JSON.stringify(o)).toBe(cardRuns)
        }
    })

    it("doesn't count down during the credits when the next episode needs a torrent pick", () => {
        expect(upNextCountdownFor("early", false)).toBe(15)
        expect(upNextCountdownFor("early", true)).toBeNull()
        expect(upNextCountdownFor("end", true)).toBe(10)
    })

    it("has no card in the mini player", () => {
        expect(upNextAllowed({ autoNextEnabled: true, canAutoAdvance: true, paused: false, ended: false, isPiPActive: false, isMiniPlayer: true, triggered: false, dismissedForGood: false })).toBe(false)
    })
})
