/**
 * Garceslab Anime: the seasons of a franchise, built from AniList relations.
 *
 * The server's `media-details/{id}` (AniList's AnimeDetailsByID, proxied and
 * cached by the server) lists one entry's relations. The main line is the
 * PREQUEL/SEQUEL chain, walked one entry at a time from the open one; each
 * step needs that entry's own relations, so the walk is capped
 * (`FRANCHISE_LIMITS`). SIDE_STORY entries of the chain are added beside it,
 * without walking their own relations.
 *
 * Ported from the TV app (src/features/seasons/domain/franchise.ts) so the
 * web's seasons row orders a franchise the same way. Pure (no React), so it
 * is unit-tested in franchise.test.ts.
 */

export type FranchiseDate = { year?: number | null; month?: number | null; day?: number | null }

/** The few fields of AniList's BaseAnime the seasons row needs. */
export type FranchiseMedia = {
    id: number
    type?: string
    format?: string
    status?: string
    episodes?: number
    isAdult?: boolean
    title?: { userPreferred?: string; english?: string; romaji?: string }
    coverImage?: { medium?: string; large?: string }
    startDate?: FranchiseDate
}

export type FranchiseEdge = { relationType: string; node: FranchiseMedia }

/** One entry's relations, slimmed down (what the client keeps in its cache). */
export type FranchiseRelations = { id: number; edges: FranchiseEdge[] }

export type FranchiseLimits = {
    /** How many PREQUEL/SEQUEL steps away from the open entry the chain goes. */
    maxDepth: number
    /** How many entries' relations are fetched for one franchise, at most. */
    maxFetches: number
    /** How many entries the row shows, at most (the open one is always kept). */
    maxEntries: number
}

/**
 * Bleach + Thousand-Year Blood War is 5 steps, Monogatari about 12 from its
 * first season. Past the caps the row is just shorter; the far entries are
 * one more hop away from the entries it does show.
 */
export const FRANCHISE_LIMITS: FranchiseLimits = { maxDepth: 12, maxFetches: 24, maxEntries: 40 }

export type FranchiseGroupKey = "seasons" | "movies" | "ovas" | "specials" | "onas" | "series"

export const FRANCHISE_GROUP_LABELS: Record<FranchiseGroupKey, string> = {
    seasons: "Seasons",
    movies: "Movies",
    ovas: "OVAs",
    specials: "Specials",
    onas: "ONAs",
    series: "Other series",
}

const GROUP_ORDER: FranchiseGroupKey[] = ["seasons", "movies", "ovas", "specials", "onas", "series"]

/** Formats that make a season when they are on the PREQUEL/SEQUEL chain (web series are ONA). */
const SEASON_FORMATS = new Set(["TV", "TV_SHORT", "ONA"])
/**
 * An ONA on the chain with fewer episodes is a web special, not a season
 * (One Piece's one-episode MONSTERS is its PREQUEL). Unknown counts (not
 * aired yet) stay seasons.
 */
const MIN_ONA_SEASON_EPISODES = 4
const NON_ANIME_FORMATS = new Set(["MANGA", "NOVEL", "ONE_SHOT", "MUSIC"])
const CHAIN_RELATIONS = new Set(["PREQUEL", "SEQUEL"])
const KEPT_RELATIONS = new Set(["PREQUEL", "SEQUEL", "SIDE_STORY", "PARENT"])

export type FranchiseEntry = {
    media: FranchiseMedia
    group: FranchiseGroupKey
    /** "Season 2", "Movie", "OVA"... */
    label: string
    year?: number
    current: boolean
    /** The first entry of its group: the row writes the group's name above it. */
    groupStart: boolean
}

function isAnime(media: FranchiseMedia | undefined): media is FranchiseMedia {
    if (!media || typeof media.id !== "number") return false
    if (media.type && media.type !== "ANIME") return false
    return !(media.format && NON_ANIME_FORMATS.has(media.format))
}

function slimMedia(media: FranchiseMedia): FranchiseMedia {
    return {
        id: media.id,
        type: media.type,
        format: media.format,
        status: media.status,
        episodes: media.episodes,
        isAdult: media.isAdult,
        title: media.title ? {
            userPreferred: media.title.userPreferred,
            english: media.title.english,
            romaji: media.title.romaji,
        } : undefined,
        coverImage: media.coverImage ? { medium: media.coverImage.medium, large: media.coverImage.large } : undefined,
        startDate: media.startDate ? {
            year: media.startDate.year,
            month: media.startDate.month,
            day: media.startDate.day,
        } : undefined,
    }
}

/**
 * Keeps only the relations the seasons row uses, and only their small
 * fields: a details response also carries characters, staff and
 * recommendations, which the row doesn't need to keep for every season.
 */
export function slimFranchiseRelations(details: {
    id: number
    relations?: { edges?: Array<{ relationType?: string | null; node?: FranchiseMedia | null } | null> | null } | null
} | null | undefined): FranchiseRelations | null {
    if (!details || typeof details.id !== "number") return null
    const edges: FranchiseEdge[] = []
    for (const edge of details.relations?.edges ?? []) {
        const relationType = edge?.relationType
        const node = edge?.node
        if (!relationType || !KEPT_RELATIONS.has(relationType) || !isAnime(node ?? undefined)) continue
        if (node!.id === details.id) continue
        edges.push({ relationType, node: slimMedia(node!) })
    }
    return { id: details.id, edges }
}

type ChainNode = { depth: number; position: number }

type Chain = {
    nodes: Map<number, ChainNode>
    /** The open entry is a side entry reached through its PARENT: it is walked from, not a season. */
    currentIsSide: boolean
}

/**
 * Breadth-first walk of the PREQUEL/SEQUEL chain from `currentId`, through
 * the entries whose relations are known. The first visit wins, so cycles and
 * branches that meet again don't loop. `position` counts steps (prequels
 * negative), an order hint for entries without a date.
 *
 * An entry outside the chain (an OVA or movie whose only link is PARENT) gets
 * its parent as a way in, so its row still shows the seasons.
 */
function walkChain(
    currentId: number,
    relationsById: ReadonlyMap<number, FranchiseRelations>,
    limits: FranchiseLimits,
): Chain {
    const chain = new Map<number, ChainNode>([[currentId, { depth: 0, position: 0 }]])
    const queue = [currentId]
    let hasChainEdge = false
    for (const edge of relationsById.get(currentId)?.edges ?? []) {
        if (CHAIN_RELATIONS.has(edge.relationType)) hasChainEdge = true
    }
    let currentIsSide = false
    if (!hasChainEdge) {
        for (const edge of relationsById.get(currentId)?.edges ?? []) {
            if (edge.relationType !== "PARENT" || chain.has(edge.node.id)) continue
            chain.set(edge.node.id, { depth: 1, position: -1 })
            queue.push(edge.node.id)
            currentIsSide = true
        }
    }

    for (let index = 0; index < queue.length; index++) {
        const id = queue[index]
        const node = chain.get(id)!
        if (node.depth >= limits.maxDepth) continue
        for (const edge of relationsById.get(id)?.edges ?? []) {
            if (!CHAIN_RELATIONS.has(edge.relationType) || chain.has(edge.node.id)) continue
            chain.set(edge.node.id, {
                depth: node.depth + 1,
                position: node.position + (edge.relationType === "SEQUEL" ? 1 : -1),
            })
            queue.push(edge.node.id)
        }
    }
    return { nodes: chain, currentIsSide }
}

/**
 * The entries whose relations the walk needs, in walk order (nearest first),
 * fetched or not: every chain entry that may lead further. The hook fetches
 * the missing ones a few at a time; each answer can extend the list.
 */
export function planFranchiseFetches(
    currentId: number,
    relationsById: ReadonlyMap<number, FranchiseRelations>,
    limits: FranchiseLimits = FRANCHISE_LIMITS,
): number[] {
    const { nodes } = walkChain(currentId, relationsById, limits)
    const plan: number[] = []
    for (const [id, node] of nodes) {
        if (node.depth >= limits.maxDepth) continue
        plan.push(id)
        if (plan.length >= limits.maxFetches) break
    }
    return plan
}

function dateKey(date: FranchiseDate | undefined): number | undefined {
    if (!date?.year) return undefined
    return date.year * 10000 + (date.month ?? 0) * 100 + (date.day ?? 0)
}

function groupFor(media: FranchiseMedia, onChain: boolean): FranchiseGroupKey {
    const format = media.format ?? ""
    const shortOna = format === "ONA" && !!media.episodes && media.episodes < MIN_ONA_SEASON_EPISODES
    if (onChain && SEASON_FORMATS.has(format) && !shortOna) return "seasons"
    if (format === "MOVIE") return "movies"
    if (format === "OVA") return "ovas"
    if (format === "ONA") return "onas"
    if (format === "TV" || format === "TV_SHORT") return "series"
    return "specials"
}

const SINGLE_LABELS: Record<FranchiseGroupKey, string> = {
    seasons: "Season",
    movies: "Movie",
    ovas: "OVA",
    specials: "Special",
    onas: "ONA",
    series: "Series",
}

export type BuildFranchiseOptions = {
    /** The profile's "adult content" setting: off hides adult entries (never the open one). */
    showAdult?: boolean
    limits?: FranchiseLimits
}

/**
 * The seasons row: the chain's TV/ONA entries as "Season 1, 2...", then the
 * movies, OVAs, specials, other ONAs and other series of the franchise, each
 * group in release order. Entries without a date take the date of the chain
 * entry before them (a sequel isn't older than its prequel); outside the
 * chain they go last. Returns [] when the open entry has no related entries.
 */
export function buildFranchise(
    current: FranchiseMedia,
    relationsById: ReadonlyMap<number, FranchiseRelations>,
    options: BuildFranchiseOptions = {},
): FranchiseEntry[] {
    const limits = options.limits ?? FRANCHISE_LIMITS
    const walked = walkChain(current.id, relationsById, limits)
    const chain = walked.nodes
    if (walked.currentIsSide) chain.delete(current.id)

    // What each entry looks like: from the edges that point to it, the open
    // entry from its own page.
    const mediaById = new Map<number, FranchiseMedia>([[current.id, current]])
    const sideIds = new Set<number>(walked.currentIsSide ? [current.id] : [])
    for (const id of [current.id, ...chain.keys()]) {
        for (const edge of relationsById.get(id)?.edges ?? []) {
            if (!mediaById.has(edge.node.id)) mediaById.set(edge.node.id, edge.node)
            if (edge.relationType === "SIDE_STORY" && !chain.has(edge.node.id)) sideIds.add(edge.node.id)
        }
    }

    const visible = (media: FranchiseMedia | undefined): media is FranchiseMedia => {
        if (!media) return false
        if (media.id === current.id) return true
        if (!isAnime(media)) return false
        return !(media.isAdult && !options.showAdult)
    }

    // Chain dates, carried forward along the chain for undated entries.
    const effectiveDate = new Map<number, number>()
    const chainOrder = Array.from(chain.entries())
        .sort((a, b) => a[1].position - b[1].position || a[0] - b[0])
    let carried = Number.NEGATIVE_INFINITY
    for (const [id] of chainOrder) {
        const own = dateKey(mediaById.get(id)?.startDate)
        if (own !== undefined) carried = Math.max(carried, own)
        effectiveDate.set(id, own ?? carried)
    }
    for (const id of sideIds) {
        effectiveDate.set(id, dateKey(mediaById.get(id)?.startDate) ?? Number.POSITIVE_INFINITY)
    }
    const position = (id: number) => chain.get(id)?.position ?? Number.POSITIVE_INFINITY

    const groups = new Map<FranchiseGroupKey, FranchiseMedia[]>()
    for (const id of [...chain.keys(), ...sideIds]) {
        const media = mediaById.get(id)
        if (!visible(media)) continue
        const key = groupFor(media, chain.has(id))
        const list = groups.get(key) ?? []
        list.push(media)
        groups.set(key, list)
    }

    const entries: FranchiseEntry[] = []
    for (const key of GROUP_ORDER) {
        const list = groups.get(key)
        if (!list?.length) continue
        list.sort((a, b) =>
            (effectiveDate.get(a.id)! - effectiveDate.get(b.id)!)
            || (position(a.id) - position(b.id))
            || (a.id - b.id))
        list.forEach((media, index) => {
            entries.push({
                media,
                group: key,
                label: key === "seasons" ? `Season ${index + 1}` : SINGLE_LABELS[key],
                year: media.startDate?.year ?? undefined,
                current: media.id === current.id,
                groupStart: index === 0,
            })
        })
    }

    if (entries.length <= 1) return []
    return capEntries(entries, limits.maxEntries)
}

/** Keeps the first `max` entries, and the open one if it fell past them. */
function capEntries(entries: FranchiseEntry[], max: number): FranchiseEntry[] {
    if (entries.length <= max) return entries
    const kept = entries.slice(0, max)
    if (!kept.some(entry => entry.current)) {
        const current = entries.find(entry => entry.current)
        if (current) kept[max - 1] = { ...current, groupStart: current.group !== kept[max - 2]?.group }
    }
    return kept
}

const LIST_STATUS: Record<string, string> = {
    CURRENT: "Watching",
    PLANNING: "Planning",
    COMPLETED: "Completed",
    DROPPED: "Dropped",
    PAUSED: "Paused",
    REPEATING: "Rewatching",
}

/**
 * The line under an entry: the profile's list status and how far it got
 * ("Watching · 40%", "Completed"), or nothing when it isn't on the list.
 * Without a known episode count (still airing) it says the episode instead.
 */
export function franchiseProgressLabel(
    listData: { status?: string | null; progress?: number | null } | null | undefined,
    episodes: number | null | undefined,
): string | undefined {
    const status = listData?.status ? LIST_STATUS[listData.status] : undefined
    if (!status) return undefined
    if (listData!.status === "COMPLETED") return status
    const progress = listData!.progress ?? 0
    if (progress <= 0) return status
    if (episodes && episodes > 0) {
        return `${status} · ${Math.min(100, Math.round(progress / episodes * 100))}%`
    }
    return `${status} · Ep ${progress}`
}
