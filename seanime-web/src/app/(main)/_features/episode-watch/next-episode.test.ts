import type { EpisodeTags_Kind } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { describeEpisodeSkip, lastAiredEpisode, nextEpisodeOffer, planNextEpisode, upNextAiringNote } from "./next-episode"

const tags = (entries: Record<number, EpisodeTags_Kind>) => new Map(Object.entries(entries).map(([k, v]) => [Number(k), v]))
const range = (from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => from + i)

describe("Skip filler and recaps", () => {
    const naruto = tags({ 63: "canon", 64: "filler", 65: "recap", 66: "filler", 67: "canon", 68: "mixed" })

    it("jumps over filler and recaps to the next canon episode", () => {
        expect(planNextEpisode({ current: 63, natural: 64, tags: naruto, skipFiller: true })).toEqual({
            episodeNumber: 67,
            skip: { from: 64, to: 66, kinds: "both" },
        })
    })

    it("keeps MIX and untagged episodes", () => {
        expect(planNextEpisode({ current: 67, natural: 68, tags: naruto, skipFiller: true })?.skip).toBeNull()
        expect(planNextEpisode({ current: 68, natural: 69, tags: naruto, skipFiller: true })?.episodeNumber).toBe(69)
    })

    it("plays the natural next episode when off, without tags or with nothing to land on", () => {
        expect(planNextEpisode({ current: 63, natural: 64, tags: naruto, skipFiller: false })?.episodeNumber).toBe(64)
        expect(planNextEpisode({ current: 63, natural: 64, tags: null, skipFiller: true })?.episodeNumber).toBe(64)
        // An anime that ends on filler.
        expect(planNextEpisode({ current: 63, natural: 64, tags: naruto, skipFiller: true, lastEpisode: 66 })?.episodeNumber).toBe(64)
        // The canon episode isn't downloaded.
        expect(planNextEpisode({ current: 63, natural: 64, tags: naruto, skipFiller: true, available: new Set([64, 65, 66]) })?.episodeNumber).toBe(64)
        expect(planNextEpisode({ current: 63, natural: null, tags: naruto, skipFiller: true })).toBeNull()
    })

    it("says what it skips", () => {
        expect(describeEpisodeSkip({ from: 64, to: 109, kinds: "filler" })).toBe("Skipping filler episodes 64–109")
        expect(describeEpisodeSkip({ from: 12, to: 12, kinds: "recap" })).toBe("Skipping recap episode 12")
        expect(describeEpisodeSkip({ from: 64, to: 66, kinds: "both" })).toBe("Skipping filler and recap episodes 64–66")
    })
})

describe("the next episode of a show still airing", () => {
    const now = 1_766_000_000
    const nextAiring = { episode: 1128, airingAt: now + 3_600 }

    it("knows which episodes aired", () => {
        expect(lastAiredEpisode(nextAiring, now)).toBe(1127)
        expect(lastAiredEpisode({ episode: 1128, airingAt: now - 1 }, now)).toBe(1128)
        expect(lastAiredEpisode(null, now)).toBeNull()
    })

    it("plays an episode that aired", () => {
        expect(nextEpisodeOffer({ current: 1126, listed: range(1, 1128), nextAiring, now })).toEqual({ kind: "play", plan: { episodeNumber: 1127, skip: null } })
    })

    it("says when the next one airs instead of playing it", () => {
        const offer = nextEpisodeOffer({ current: 1127, listed: range(1, 1128), nextAiring, now })
        expect(offer).toEqual({ kind: "airs", episodeNumber: 1128, airingAt: nextAiring.airingAt })
        expect(upNextAiringNote({ episodeNumber: 1128, airingAt: Date.UTC(2026, 11, 6, 14, 30) / 1000 }, "UTC")).toBe("Episode 1128 airs Sun, Dec 6, 2:30 PM")
        expect(upNextAiringNote({ episodeNumber: 1130, airingAt: null })).toBe("Episode 1130 hasn't aired yet")
    })

    it("never offers an aired filler episode when the canon one hasn't aired", () => {
        const offer = nextEpisodeOffer({ current: 1125, nextAiring: { episode: 1127, airingAt: now + 60 }, now, tags: tags({ 1126: "filler" }), skipFiller: true })
        expect(offer).toEqual({ kind: "airs", episodeNumber: 1127, airingAt: now + 60 })
    })

    it("offers nothing after the last episode of a finished show", () => {
        expect(nextEpisodeOffer({ current: 12, listed: range(1, 12), total: 12, now })).toBeNull()
        expect(nextEpisodeOffer({ current: 11, listed: range(1, 12), total: 12, now })?.kind).toBe("play")
    })

    it("plays the next downloaded file whatever the schedule says", () => {
        expect(nextEpisodeOffer({ current: 1127, listed: [1127, 1128], listedArePlayable: true, nextAiring, now })?.kind).toBe("play")
    })
})
