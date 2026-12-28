import { describe, expect, it } from "vitest"
import { formatTimeUntil, hasAired, nextLabelUpdateDelay, pickUpcomingEpisodes } from "./upcoming-episodes"

const ep = (mediaId: number, episodeNumber: number, airingAt: number, baseAnime: { status?: string, isAdult?: boolean } = { status: "RELEASING" }) =>
    ({ mediaId, episodeNumber, airingAt, baseAnime })

describe("upcoming episodes", () => {
    it("keeps caught-up airing shows on the Watching list, soonest first", () => {
        const episodes = [
            ep(1, 8, 2000),
            ep(2, 4, 1000),
            ep(3, 6, 500), // behind: it is in Continue watching instead
            ep(5, 1, 100), // on Planning
            ep(6, 3, 100), // not on the lists
            null,
        ]
        const listData = {
            "1": { status: "CURRENT", progress: 7 },
            "2": { status: "CURRENT", progress: 3 },
            "3": { status: "CURRENT", progress: 2 },
            "5": { status: "PLANNING", progress: 0 },
        }
        expect(pickUpcomingEpisodes(episodes, listData).map(item => [item.mediaId, item.episodeNumber])).toEqual([[2, 4], [1, 8]])
    })

    it("leaves out adult shows unless allowed, finished shows and duplicates", () => {
        const episodes = [
            ep(1, 8, 2000),
            ep(2, 4, 1000, { status: "RELEASING", isAdult: true }),
            ep(3, 4, 1000, { status: "FINISHED" }),
            ep(1, 8, 2000),
        ]
        const listData = {
            "1": { status: "CURRENT", progress: 7 },
            "2": { status: "CURRENT", progress: 3 },
            "3": { status: "CURRENT", progress: 3 },
        }
        expect(pickUpcomingEpisodes(episodes, listData).map(item => item.mediaId)).toEqual([1])
        expect(pickUpcomingEpisodes(episodes, listData, { allowAdult: true }).map(item => item.mediaId)).toEqual([2, 1])
    })

    it("a show not started yet counts from progress 0", () => {
        expect(pickUpcomingEpisodes([ep(9, 1, 10)], { "9": { status: "CURRENT" } }).map(item => item.episodeNumber)).toEqual([1])
        expect(pickUpcomingEpisodes(undefined, {})).toEqual([])
    })

    it("aired once the time has passed", () => {
        expect(hasAired(100, 99_999)).toBe(false)
        expect(hasAired(100, 100_000)).toBe(true)
    })

    it("the countdown reads in minutes, hours or days", () => {
        const now = 1_000_000 * 1000
        const at = (seconds: number) => 1_000_000 + seconds
        expect(formatTimeUntil(at(30), now)).toBe("in less than a minute")
        expect(formatTimeUntil(at(12 * 60), now)).toBe("in 12 min")
        expect(formatTimeUntil(at(5 * 3600 + 20 * 60), now)).toBe("in 5 h 20 min")
        expect(formatTimeUntil(at(3 * 3600), now)).toBe("in 3 h")
        expect(formatTimeUntil(at(30 * 3600), now)).toBe("in 1 day")
        expect(formatTimeUntil(at(6 * 86400 + 3600), now)).toBe("in 6 days")
    })

    it("the countdown is redrawn each minute and when the episode airs", () => {
        expect(nextLabelUpdateDelay(1000, 1000 * 1000)).toBeNull()
        expect(nextLabelUpdateDelay(1000 + 3600, 1000 * 1000)).toBe(60_000)
        expect(nextLabelUpdateDelay(1000 + 10, 1000 * 1000)).toBe(10_500)
    })
})
