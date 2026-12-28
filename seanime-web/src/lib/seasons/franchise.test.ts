import assert from "node:assert/strict"
import { test } from "vitest"
import {
    buildFranchise,
    FRANCHISE_LIMITS,
    type FranchiseMedia,
    type FranchiseRelations,
    franchiseProgressLabel,
    planFranchiseFetches,
    slimFranchiseRelations,
} from "./franchise"

type Spec = { format?: string; year?: number; month?: number; adult?: boolean; type?: string; episodes?: number }

/** A tiny AniList: media by id and the relations of each one. */
function world(media: Record<number, Spec>, links: Array<[number, string, number]>) {
    const node = (id: number): FranchiseMedia => {
        const spec = media[id] ?? {}
        return {
            id,
            type: spec.type ?? "ANIME",
            format: spec.format ?? "TV",
            isAdult: spec.adult ?? false,
            episodes: spec.episodes,
            title: { userPreferred: `Media ${id}` },
            startDate: spec.year ? { year: spec.year, month: spec.month ?? 1, day: 1 } : undefined,
        }
    }
    const relations = new Map<number, FranchiseRelations>()
    for (const id of Object.keys(media).map(Number)) relations.set(id, { id, edges: [] })
    for (const [from, relationType, to] of links) {
        relations.get(from)!.edges.push({ relationType, node: node(to) })
    }
    return { node, relations }
}

/** Both directions of a PREQUEL/SEQUEL link, as AniList lists them. */
function sequel(prequel: number, next: number): Array<[number, string, number]> {
    return [[prequel, "SEQUEL", next], [next, "PREQUEL", prequel]]
}

const summary = (entries: ReturnType<typeof buildFranchise>) =>
    entries.map(entry => `${entry.label}:${entry.media.id}${entry.current ? "*" : ""}`)

const cases: Array<{
    name: string
    media: Record<number, Spec>
    links: Array<[number, string, number]>
    current: number
    showAdult?: boolean
    expected: string[]
}> = [
    {
        name: "a plain chain is numbered by release date from any season",
        media: { 1: { year: 2017 }, 2: { year: 2022 }, 3: { year: 2025 } },
        links: [...sequel(1, 2), ...sequel(2, 3)],
        current: 3,
        expected: ["Season 1:1", "Season 2:2", "Season 3:3*"],
    },
    {
        name: "a movie on the chain goes to Movies, the seasons keep their numbers (Made in Abyss)",
        media: { 1: { year: 2017 }, 2: { format: "MOVIE", year: 2020 }, 3: { year: 2022 }, 4: { format: "ONA", year: 2019 } },
        links: [...sequel(1, 2), ...sequel(2, 3), [1, "SIDE_STORY", 4]],
        current: 1,
        expected: ["Season 1:1*", "Season 2:3", "Movie:2", "ONA:4"],
    },
    {
        name: "side stories are grouped by format: movies, OVAs, specials, other series",
        media: {
            1: { year: 2010 }, 2: { year: 2012 },
            10: { format: "OVA", year: 2013 }, 11: { format: "MOVIE", year: 2014 }, 12: { format: "MOVIE", year: 2011 },
            13: { format: "SPECIAL", year: 2012 }, 14: { format: "TV", year: 2015 },
        },
        links: [...sequel(1, 2), [1, "SIDE_STORY", 10], [1, "SIDE_STORY", 11], [2, "SIDE_STORY", 12], [2, "SIDE_STORY", 13], [2, "SIDE_STORY", 14]],
        current: 2,
        expected: ["Season 1:1", "Season 2:2*", "Movie:12", "Movie:11", "OVA:10", "Special:13", "Series:14"],
    },
    {
        name: "an ONA web series on the chain is a season, a one-episode ONA prequel is not (One Piece's MONSTERS)",
        media: { 1: { year: 1999 }, 2: { format: "ONA", year: 2024, episodes: 1 }, 3: { format: "ONA", year: 2025, episodes: 12 }, 4: { format: "ONA", year: 2026 } },
        links: [...sequel(2, 1), ...sequel(1, 3), ...sequel(3, 4)],
        current: 1,
        expected: ["Season 1:1*", "Season 2:3", "Season 3:4", "ONA:2"],
    },
    {
        name: "a branch (two sequels) keeps both, by date",
        media: { 1: { year: 2010 }, 2: { year: 2013 }, 3: { year: 2012 }, 4: { year: 2015 } },
        links: [...sequel(1, 2), ...sequel(1, 3), ...sequel(2, 4)],
        current: 4,
        expected: ["Season 1:1", "Season 2:3", "Season 3:2", "Season 4:4*"],
    },
    {
        name: "a cycle in the relations doesn't loop or repeat entries",
        media: { 1: { year: 2010 }, 2: { year: 2011 }, 3: { year: 2012 } },
        links: [...sequel(1, 2), ...sequel(2, 3), ...sequel(3, 1)],
        current: 2,
        expected: ["Season 1:1", "Season 2:2*", "Season 3:3"],
    },
    {
        name: "undated chain entries follow the entry before them; undated side entries go last",
        media: { 1: { year: 2020 }, 2: {}, 3: { year: 2021 }, 4: { format: "OVA" }, 5: { format: "OVA", year: 2022 } },
        links: [...sequel(1, 2), ...sequel(2, 3), [1, "SIDE_STORY", 4], [1, "SIDE_STORY", 5]],
        current: 1,
        expected: ["Season 1:1*", "Season 2:2", "Season 3:3", "OVA:5", "OVA:4"],
    },
    {
        name: "an announced sequel without any date comes after the aired seasons",
        media: { 1: { year: 2020 }, 2: { year: 2022 }, 3: {} },
        links: [...sequel(1, 2), ...sequel(2, 3)],
        current: 2,
        expected: ["Season 1:1", "Season 2:2*", "Season 3:3"],
    },
    {
        name: "an OVA reached only through PARENT shows the seasons and itself as an OVA",
        media: { 1: { year: 2010 }, 2: { year: 2012 }, 9: { format: "OVA", year: 2011 } },
        links: [...sequel(1, 2), [9, "PARENT", 1], [1, "SIDE_STORY", 9]],
        current: 9,
        expected: ["Season 1:1", "Season 2:2", "OVA:9*"],
    },
    {
        name: "a TV spin-off reached through PARENT is not numbered as a season",
        media: { 1: { year: 2010 }, 9: { format: "TV", year: 2014 } },
        links: [[9, "PARENT", 1]],
        current: 9,
        expected: ["Season 1:1", "Series:9*"],
    },
    {
        name: "adult entries are hidden unless the profile allows them, the open one never",
        media: { 1: { year: 2010 }, 2: { year: 2012, adult: true }, 3: { format: "OVA", year: 2013, adult: true } },
        links: [...sequel(1, 2), [1, "SIDE_STORY", 3]],
        current: 1,
        expected: [],
    },
    {
        name: "adult entries show when the profile allows them",
        media: { 1: { year: 2010 }, 2: { year: 2012, adult: true } },
        links: [...sequel(1, 2)],
        current: 1,
        showAdult: true,
        expected: ["Season 1:1*", "Season 2:2"],
    },
    {
        name: "an adult open entry is still shown on its own page",
        media: { 1: { year: 2010 }, 2: { year: 2012, adult: true } },
        links: [...sequel(1, 2)],
        current: 2,
        expected: ["Season 1:1", "Season 2:2*"],
    },
    {
        name: "manga and music relations are ignored",
        media: { 1: { year: 2010 }, 2: { type: "MANGA", format: "MANGA", year: 2008 }, 3: { format: "MUSIC", year: 2011 } },
        links: [[1, "SIDE_STORY", 2], [1, "SIDE_STORY", 3]],
        current: 1,
        expected: [],
    },
    {
        name: "an entry without relations gets no row",
        media: { 1: { year: 2010 } },
        links: [],
        current: 1,
        expected: [],
    },
    {
        name: "relations outside the franchise line (spin-off, alternative, summary) are left out",
        media: { 1: { year: 2010 }, 2: { year: 2012 }, 3: { year: 2015 }, 4: { format: "MOVIE", year: 2011 } },
        links: [[1, "SPIN_OFF", 2], [1, "ALTERNATIVE", 3], [1, "SUMMARY", 4]],
        current: 1,
        expected: [],
    },
    {
        name: "side stories of a side story are not followed",
        media: { 1: { year: 2010 }, 2: { format: "OVA", year: 2011 }, 3: { format: "OVA", year: 2012 } },
        links: [[1, "SIDE_STORY", 2], [2, "SIDE_STORY", 3]],
        current: 1,
        expected: ["Season 1:1*", "OVA:2"],
    },
]

for (const testCase of cases) {
    test(`seasons row: ${testCase.name}`, () => {
        const { node, relations } = world(testCase.media, testCase.links)
        // Raw edges keep manga and music; slimming drops them as the hook does.
        const slim = new Map(Array.from(relations, ([id, value]) => [id, slimFranchiseRelations({
            id,
            relations: { edges: value.edges },
        })!]))
        const entries = buildFranchise(node(testCase.current), slim, { showAdult: testCase.showAdult })
        assert.deepEqual(summary(entries), testCase.expected)
    })
}

test("seasons row: each group's first entry starts the group", () => {
    const { node, relations } = world(
        { 1: { year: 2010 }, 2: { year: 2012 }, 3: { format: "MOVIE", year: 2013 }, 4: { format: "MOVIE", year: 2014 } },
        [...sequel(1, 2), [2, "SIDE_STORY", 3], [2, "SIDE_STORY", 4]],
    )
    const entries = buildFranchise(node(1), relations)
    assert.deepEqual(entries.map(entry => entry.groupStart), [true, false, true, false])
    assert.deepEqual(entries.map(entry => entry.year), [2010, 2012, 2013, 2014])
})

test("seasons row: only fetched entries are walked; unfetched ones still show", () => {
    const { node, relations } = world({ 1: { year: 2010 }, 2: { year: 2012 }, 3: { year: 2014 } }, [...sequel(1, 2), ...sequel(2, 3)])
    relations.delete(2)
    assert.deepEqual(summary(buildFranchise(node(1), relations)), ["Season 1:1*", "Season 2:2"])
})

test("seasons row: a long franchise is capped, keeping the open entry", () => {
    const media: Record<number, Spec> = { 1: { year: 2000 } }
    const links: Array<[number, string, number]> = []
    for (let id = 100; id < 160; id++) {
        media[id] = { format: "MOVIE", year: 2001 + id - 100 }
        links.push([1, "SIDE_STORY", id])
    }
    const { node, relations } = world(media, links)
    const limits = { ...FRANCHISE_LIMITS, maxEntries: 10 }
    const entries = buildFranchise(node(1), relations, { limits })
    assert.equal(entries.length, 10)
    assert.equal(entries[0].current, true)
})

test("seasons row: the open entry past the cap replaces the last one", () => {
    const media: Record<number, Spec> = {}
    const links: Array<[number, string, number]> = []
    for (let id = 1; id <= 20; id++) {
        media[id] = { year: 2000 + id }
        if (id > 1) links.push(...sequel(id - 1, id))
    }
    const { node, relations } = world(media, links)
    const entries = buildFranchise(node(20), relations, { limits: { ...FRANCHISE_LIMITS, maxDepth: 30, maxEntries: 5 } })
    assert.deepEqual(summary(entries), ["Season 1:1", "Season 2:2", "Season 3:3", "Season 4:4", "Season 20:20*"])
})

test("fetch plan: starts at the open entry and grows as relations arrive, nearest first", () => {
    const { relations } = world({ 1: {}, 2: {}, 3: {}, 4: {}, 9: { format: "OVA" } }, [
        ...sequel(1, 2), ...sequel(2, 3), ...sequel(3, 4), [2, "SIDE_STORY", 9],
    ])
    const known = new Map<number, FranchiseRelations>()
    assert.deepEqual(planFranchiseFetches(2, known), [2])
    known.set(2, relations.get(2)!)
    assert.deepEqual(planFranchiseFetches(2, known), [2, 1, 3], "side stories are not fetched")
    known.set(1, relations.get(1)!)
    known.set(3, relations.get(3)!)
    assert.deepEqual(planFranchiseFetches(2, known), [2, 1, 3, 4])
})

test("fetch plan: depth and fetch caps bound a long chain", () => {
    const media: Record<number, Spec> = {}
    const links: Array<[number, string, number]> = []
    for (let id = 1; id <= 50; id++) {
        media[id] = {}
        if (id > 1) links.push(...sequel(id - 1, id))
    }
    const { relations } = world(media, links)
    const deep = planFranchiseFetches(25, relations, { maxDepth: 3, maxFetches: 100, maxEntries: 40 })
    // Entries at the last step show in the row but are not fetched: they lead no further.
    assert.deepEqual(deep, [25, 24, 26, 23, 27])
    const few = planFranchiseFetches(25, relations, { maxDepth: 30, maxFetches: 4, maxEntries: 40 })
    assert.deepEqual(few, [25, 24, 26, 23])
})

test("fetch plan: a cycle ends", () => {
    const { relations } = world({ 1: {}, 2: {}, 3: {} }, [...sequel(1, 2), ...sequel(2, 3), ...sequel(3, 1)])
    assert.deepEqual(planFranchiseFetches(1, relations).sort(), [1, 2, 3])
})

test("fetch plan: an OVA walks from its parent", () => {
    const { relations } = world({ 1: {}, 2: {}, 9: { format: "OVA" } }, [...sequel(1, 2), [9, "PARENT", 1]])
    assert.deepEqual(planFranchiseFetches(9, relations), [9, 1, 2])
})

test("slimming keeps the small fields of the kept relations", () => {
    const slim = slimFranchiseRelations({
        id: 1,
        relations: {
            edges: [
                { relationType: "SEQUEL", node: { id: 2, type: "ANIME", format: "TV", title: { userPreferred: "B" }, startDate: { year: 2020 }, description: "long" } as FranchiseMedia },
                { relationType: "ADAPTATION", node: { id: 3, type: "MANGA", format: "MANGA" } },
                { relationType: "CHARACTER", node: { id: 4, type: "ANIME" } },
                { relationType: "SEQUEL", node: null },
                null,
                { relationType: "PREQUEL", node: { id: 1, type: "ANIME" } },
            ],
        },
    })
    assert.equal(slim?.edges.length, 1)
    assert.equal(slim?.edges[0].node.id, 2)
    assert.equal("description" in slim!.edges[0].node, false)
    assert.equal(slimFranchiseRelations(null), null)
    assert.deepEqual(slimFranchiseRelations({ id: 5 }), { id: 5, edges: [] })
})

const progressCases: Array<[string, Parameters<typeof franchiseProgressLabel>[0], number | undefined, string | undefined]> = [
    ["not on the list", undefined, 12, undefined],
    ["planning, nothing watched", { status: "PLANNING", progress: 0 }, 12, "Planning"],
    ["watching with a known count", { status: "CURRENT", progress: 5 }, 12, "Watching · 42%"],
    ["watching while airing (no count)", { status: "CURRENT", progress: 5 }, undefined, "Watching · Ep 5"],
    ["completed", { status: "COMPLETED", progress: 12 }, 12, "Completed"],
    ["progress past the count is 100%", { status: "REPEATING", progress: 14 }, 12, "Rewatching · 100%"],
    ["paused", { status: "PAUSED", progress: 1 }, 4, "Paused · 25%"],
    ["unknown status", { status: "SOMETHING", progress: 1 }, 4, undefined],
]

for (const [name, listData, episodes, expected] of progressCases) {
    test(`progress label: ${name}`, () => {
        assert.equal(franchiseProgressLabel(listData, episodes), expected)
    })
}
