import { describe, expect, it } from "vitest"
import type { MKVParser_SubtitleEvent, MKVParser_TrackInfo, SubTranslate_JobStatus, SubTranslate_Lines } from "@/api/generated/types"
import { isPermanentRequestError, STATUS_REFRESH_MS, TranslatedTrackDeps, TranslatedTrackSession, TranslatedTrackTarget } from "./native-player-translation"

const TITLE = "Español latino (traducción automática)"
const TRACK = { number: 90001, title: TITLE, lang: "es-419", codec: "S_TEXT/ASS", header: "[Script Info]\n\n[V4+ Styles]\nStyle: Default,Arial,20\n" }
const SPANISH_FIRST = "es-419,spa,es,spanish,eng,en,english"

function status(over: Partial<SubTranslate_JobStatus> = {}): SubTranslate_JobStatus & { jobId: string, track: typeof TRACK } {
    return { state: "translating", jobId: "j1", kind: "translate", progress: 10, etaSec: 0, seq: 0, autoTranslate: true, track: TRACK, ...over } as any
}

const line = (readOrder: number, start: number, pending = false, text = pending ? "orig" : "es") =>
    ({ trackNumber: 90001, readOrder, start, end: start + 2, text, pending })

/** The subtitle manager as the session sees it. */
class FakeManager implements TranslatedTrackTarget {
    tracks: { number: number, language?: string, label?: string, forced?: boolean, default?: boolean }[]
    selected: number | null
    events = new Map<string, MKVParser_SubtitleEvent>()
    upserts = 0
    added: MKVParser_TrackInfo[] = []
    selectCalls: number[] = []
    userPicked = false

    constructor(tracks: FakeManager["tracks"], selected: number | null) {
        this.tracks = tracks
        this.selected = selected
    }

    getTracks() { return this.tracks }
    getSelectedTrackNumberOrNull() { return this.selected }
    async selectTrack(n: number) {
        this.selectCalls.push(n)
        this.selected = n
    }
    async addEventTrack(track: MKVParser_TrackInfo, options?: { select?: boolean }) {
        expect(options?.select).toBe(false) // never switches to it when it is added
        this.added.push(track)
        this.tracks = [...this.tracks.filter(t => t.number !== track.number), { number: track.number, language: track.language, label: track.name }]
    }
    async upsertSubtitleEvents(_n: number, events: MKVParser_SubtitleEvent[]) {
        this.upserts++
        for (const e of events) this.events.set(e.extraData!._id, e)
    }
    setTrackLabel(n: number, label: string) {
        this.tracks = this.tracks.map(t => t.number === n ? { ...t, label } : t)
    }
    hasUserSelection() { return this.userPicked }
    label() { return this.tracks.find(t => t.number === 90001)?.label }
}

/** Requests answered by hand, timers run by hand. */
function fakeDeps(prefs = SPANISH_FIRST) {
    const pending: { since: number, gap: string, resolve: (v: SubTranslate_Lines) => void, reject: (e: unknown) => void }[] = []
    const statusCalls: string[] = []
    const positions: [number, boolean][] = []
    let nextStatus: SubTranslate_JobStatus | undefined
    const timers = new Map<number, { fn: () => void, ms: number }>()
    let timerId = 0
    const deps: TranslatedTrackDeps = {
        fetchLines: (_job, since, gap) => new Promise((resolve, reject) => pending.push({ since, gap, resolve, reject })),
        fetchStatus: async job => {
            statusCalls.push(job)
            return nextStatus
        },
        sendPosition: async (_job, pos, paused) => {
            positions.push([pos, paused])
        },
        preferences: () => ({ preferredSubtitleLanguage: prefs, preferredSubtitleBlacklist: "" }),
        setTimer: (fn, ms) => {
            timers.set(++timerId, { fn, ms })
            return timerId
        },
        clearTimer: h => {
            timers.delete(h as number)
        },
    }
    return {
        deps, pending, statusCalls, positions, timers,
        setNextStatus: (s: SubTranslate_JobStatus) => { nextStatus = s },
        runTimers: (ms: number) => {
            for (const [id, t] of [...timers]) {
                if (t.ms === ms) {
                    timers.delete(id)
                    t.fn()
                }
            }
        },
    }
}

const flush = () => new Promise(r => setTimeout(r, 0))

async function answer(f: ReturnType<typeof fakeDeps>, res: Partial<SubTranslate_Lines>) {
    const req = f.pending.shift()
    expect(req).toBeDefined()
    req!.resolve({ jobId: "j1", seq: 0, complete: false, lines: [], ...res })
    await flush()
    await flush()
    return req!
}

describe("the translated track in the web player", () => {
    it("appears only for a file with a translation job", () => {
        const f = fakeDeps()
        expect(TranslatedTrackSession.from({ state: "has-spanish", progress: 0, etaSec: 0, seq: 0, autoTranslate: true }, f.deps)).toBeNull()
        expect(TranslatedTrackSession.from({ state: "none", progress: 0, etaSec: 0, seq: 0, autoTranslate: false }, f.deps)).toBeNull()
        expect(TranslatedTrackSession.from(status(), f.deps)).not.toBeNull()
    })

    it("is added without switching to it, with its percentage, and gets the lines so far", async () => {
        const f = fakeDeps()
        const m = new FakeManager([{ number: 3, language: "eng", label: "English" }], 3)
        const s = TranslatedTrackSession.from(status({ progress: 10, gapFallback: "source" }), f.deps)!
        await s.attach(m)
        await flush()
        expect(m.added).toHaveLength(1)
        expect(m.label()).toBe(`${TITLE} · 10 %`)
        expect(m.selected).toBe(3)
        const req = await answer(f, { seq: 4, lines: [line(1, 10), line(2, 20, true)] })
        expect(req.since).toBe(0)
        expect(req.gap).toBe("source")
        expect(m.events.size).toBe(2)
        s.dispose()
    })

    it("fills in as lines arrive: a status or chunk event asks /lines?since=<seq>, one request at a time", async () => {
        const f = fakeDeps()
        const m = new FakeManager([], null)
        const s = TranslatedTrackSession.from(status(), f.deps)!
        await s.attach(m)
        await flush()
        await answer(f, { seq: 4, lines: [line(1, 10, true)] })
        expect(f.pending).toHaveLength(0)

        // Nothing newer: nothing asked.
        s.onChunk({ jobId: "j1", seq: 4 })
        s.onStatus(status({ seq: 4, progress: 20 }))
        expect(f.pending).toHaveLength(0)
        expect(m.label()).toBe(`${TITLE} · 20 %`)

        // Another job's events are not this track's.
        s.onChunk({ jobId: "other", seq: 99 })
        s.onStatus(status({ jobId: "other", seq: 99, progress: 80 }))
        expect(f.pending).toHaveLength(0)
        expect(m.label()).toBe(`${TITLE} · 20 %`)

        // Newer: one request; more events meanwhile make one more after it, not one each.
        s.onChunk({ jobId: "j1", seq: 5 })
        s.onChunk({ jobId: "j1", seq: 6 })
        s.onStatus(status({ seq: 7 }))
        expect(f.pending).toHaveLength(1)
        const first = await answer(f, { seq: 6, lines: [line(1, 10, false, "hola")] })
        expect(first.since).toBe(4)
        expect(m.events.get("subtranslate:1")!.text).toBe("hola") // the translation replaced the original
        expect(f.pending).toHaveLength(1)
        expect(f.pending[0].since).toBe(6)
        await answer(f, { seq: 7 })
        expect(f.pending).toHaveLength(0)
        s.dispose()
    })

    it("a failed request is tried again later, not in a loop", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status(), f.deps)!
        await s.attach(new FakeManager([], null))
        await flush()
        f.pending.shift()!.reject(new Error("network"))
        await flush()
        await flush()
        expect(f.pending).toHaveLength(0)
        expect([...f.timers.values()].map(t => t.ms)).toContain(5_000)
        f.runTimers(5_000)
        expect(f.pending).toHaveLength(1)
        s.dispose()
        expect(f.timers.size).toBe(0)
    })

    it("stops asking when the job is gone (404), keeps the lines it has", async () => {
        const f = fakeDeps()
        const m = new FakeManager([], null)
        const s = TranslatedTrackSession.from(status(), f.deps)!
        await s.attach(m)
        await flush()
        await answer(f, { seq: 2, lines: [line(1, 10)] })
        s.onChunk({ jobId: "j1", seq: 3 })
        f.pending.shift()!.reject({ response: { status: 404 } })
        await flush()
        await flush()
        expect(f.timers.size).toBe(0) // no retry, no status check
        s.onChunk({ jobId: "j1", seq: 4 })
        s.onStatus(status({ seq: 5 }))
        expect(f.pending).toHaveLength(0)
        expect(m.events.size).toBe(1)
        s.dispose()
    })

    it("only 4xx answers other than a timeout or a rate limit are permanent", () => {
        expect(isPermanentRequestError({ response: { status: 404 } })).toBe(true)
        expect(isPermanentRequestError({ response: { status: 403 } })).toBe(true)
        expect(isPermanentRequestError({ response: { status: 429 } })).toBe(false)
        expect(isPermanentRequestError({ response: { status: 408 } })).toBe(false)
        expect(isPermanentRequestError({ response: { status: 502 } })).toBe(false)
        expect(isPermanentRequestError(new Error("network"))).toBe(false)
        expect(isPermanentRequestError(null)).toBe(false)
    })

    it("checks the status slowly while the job runs (a missed event), not once done", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status({ seq: 0 }), f.deps)!
        const m = new FakeManager([], null)
        await s.attach(m)
        await flush()
        await answer(f, { seq: 2 })
        f.setNextStatus(status({ state: "ready", progress: 100, seq: 9 }))
        f.runTimers(STATUS_REFRESH_MS)
        await flush()
        expect(f.statusCalls).toEqual(["j1"])
        expect(m.label()).toBe(TITLE) // finished: no percentage
        expect(f.pending).toHaveLength(1) // and the rest of the lines
        expect([...f.timers.values()].some(t => t.ms === STATUS_REFRESH_MS)).toBe(false)
        s.dispose()
    })

    it("tells the server about seeks and pauses while the job runs", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status(), f.deps)!
        s.onPosition(600, false)
        s.onPosition(610, true)
        await flush()
        expect(f.positions).toEqual([[600, false], [610, true]])
        s.onStatus(status({ state: "ready", progress: 100 }))
        s.onPosition(700, false)
        await flush()
        expect(f.positions).toHaveLength(2)
        s.dispose()
    })

    it("a new subtitle manager of the same playback gets the track and every line again", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status(), f.deps)!
        const a = new FakeManager([], null)
        await s.attach(a)
        await flush()
        await answer(f, { seq: 3, lines: [line(1, 10), line(2, 20)] })
        s.detach(a)
        const b = new FakeManager([], null)
        await s.attach(b)
        expect(b.added).toHaveLength(1)
        expect(b.events.size).toBe(2)
        s.dispose()
    })

    it("an answer that comes after the player closed touches nothing", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status(), f.deps)!
        const m = new FakeManager([], null)
        await s.attach(m)
        await flush()
        s.onChunk({ jobId: "j1", seq: 9 }) // asked again after the first answer
        s.dispose()
        await answer(f, { seq: 9, lines: [line(1, 10)] })
        expect(m.events.size).toBe(0)
        expect(f.pending).toHaveLength(0)
        expect(f.timers.size).toBe(0)
    })

    it("lines that come before the manager exists are kept for it", async () => {
        const f = fakeDeps()
        const s = TranslatedTrackSession.from(status(), f.deps)!
        s.requestLines()
        await answer(f, { seq: 3, lines: [line(1, 10)] })
        const m = new FakeManager([], null)
        await s.attach(m)
        expect(m.events.size).toBe(1)
        s.dispose()
    })
})

describe("switching to the translated track by itself", () => {
    async function playing(opts: { prefs?: string, tracks?: FakeManager["tracks"], selected?: number | null, autoTranslate?: boolean } = {}) {
        const f = fakeDeps(opts.prefs)
        const m = new FakeManager(opts.tracks ?? [{ number: 3, language: "eng", label: "English" }], opts.selected === undefined ? 3 : opts.selected)
        const s = TranslatedTrackSession.from(status({ autoTranslate: opts.autoTranslate ?? true }), f.deps)!
        await s.attach(m)
        await flush()
        return { f, m, s }
    }
    let clock = 0
    const tick = async (s: TranslatedTrackSession, pos: number) => {
        clock += 5_000
        s.onTimeUpdate(pos, clock)
        await flush()
    }

    it("Spanish-first profile without Spanish: English until the translation has lines near the position", async () => {
        const { f, m, s } = await playing()
        await tick(s, 100)
        expect(m.selected).toBe(3) // nothing translated yet
        await answer(f, { seq: 2, lines: [line(1, 100, true), line(2, 400)] })
        await tick(s, 100)
        expect(m.selected).toBe(3) // only the original shown while waiting near here
        s.onChunk({ jobId: "j1", seq: 3 })
        await answer(f, { seq: 3, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selected).toBe(90001)
        s.dispose()
    })

    it("switches once a translated line is near, and only once", async () => {
        const { f, m, s } = await playing()
        await answer(f, { seq: 2, lines: [line(1, 110)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([90001])
        // The person goes back to English: not switched again.
        m.selected = 3
        await tick(s, 100)
        expect(m.selectCalls).toEqual([90001])
        s.dispose()
    })

    it("never overrides a track the person picked", async () => {
        const tracks = [{ number: 3, language: "eng", label: "English" }, { number: 4, language: "fre", label: "Français" }]
        const { f, m, s } = await playing({ tracks, selected: 4 })
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([])
        s.dispose()
    })

    it("never overrides a hand pick of the player's own default track (English chosen on purpose)", async () => {
        const { f, m, s } = await playing()
        m.userPicked = true // the person picked English in the menu; it was already the player's choice
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([])
        expect(m.selected).toBe(3)
        s.dispose()
    })

    it("waits while the player hasn't picked its track yet", async () => {
        const { f, m, s } = await playing({ selected: null })
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([])
        m.selected = 3 // the player's own start is done
        await tick(s, 100)
        expect(m.selectCalls).toEqual([90001])
        s.dispose()
    })

    it("a forced Spanish signs track doesn't stop it", async () => {
        // The player's own rule starts on the signs (the only Spanish track); the translation,
        // full dialogue, replaces it once it is there.
        const tracks = [{ number: 3, language: "eng", label: "English" }, { number: 4, language: "spa", label: "Signs", forced: true }]
        const { f, m, s } = await playing({ tracks, selected: 4 })
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([90001])
        s.dispose()
    })

    it("English-first profile: never by itself (the track is still in the list)", async () => {
        const { f, m, s } = await playing({ prefs: "en,eng,english" })
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([])
        expect(m.label()).toContain(TITLE)
        s.dispose()
    })

    it("the profile's automatic translation is off: never by itself", async () => {
        const { f, m, s } = await playing({ autoTranslate: false })
        await answer(f, { seq: 2, lines: [line(1, 100)] })
        await tick(s, 100)
        expect(m.selectCalls).toEqual([])
        s.dispose()
    })
})
