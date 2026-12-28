import { describe, expect, it } from "vitest"
import {
    COMPLETION_MAX_AGE_MS,
    COMPLETION_MAX_ATTEMPTS,
    type CompletionSaveDeps,
    type CompletionSaveOutcome,
    completionRetryDelayMs,
    completionSaveKey,
    createCompletionSaveQueue,
    isPermanentCompletionFailure,
    parseCompletionQueue,
    type PendingCompletionSave,
} from "./completion-save-queue"

/** Fake clock and timers: advance() runs the timers that are due, in order. */
function fakeClock(start = 1_000_000) {
    let now = start
    let nextId = 1
    const timers = new Map<number, { at: number, fn: () => void }>()
    return {
        now: () => now,
        setTimer: (fn: () => void, ms: number) => {
            const id = nextId++
            timers.set(id, { at: now + ms, fn })
            return id
        },
        clearTimer: (handle: unknown) => {
            timers.delete(handle as number)
        },
        pendingTimers: () => timers.size,
        nextDelay: () => Math.min(...Array.from(timers.values()).map(t => t.at - now)),
        async advance(ms: number) {
            const target = now + ms
            for (; ;) {
                await settle()
                const due = Array.from(timers.entries())
                    .filter(([, t]) => t.at <= target)
                    .sort((a, b) => a[1].at - b[1].at)[0]
                if (!due) break
                timers.delete(due[0])
                now = due[1].at
                due[1].fn()
                await settle()
            }
            now = target
            await settle()
        },
    }
}

async function settle() {
    for (let i = 0; i < 10; i++) await Promise.resolve()
}

type Reply = "ok" | { status?: number, error: string } | "hang"

/** A fake update-progress endpoint answering from a script (then "ok"). */
function fakeServer(script: Reply[] = []) {
    const replies = [...script]
    const calls: PendingCompletionSave[] = []
    const successes: string[] = []
    const hanging: (() => void)[] = []
    return {
        calls,
        successes,
        /** Lets the hanging requests succeed. */
        release() {
            for (const resolve of hanging.splice(0)) resolve()
        },
        send: async (save: PendingCompletionSave) => {
            calls.push({ ...save })
            const reply = replies.shift() ?? "ok"
            if (reply === "hang") {
                await new Promise<void>(resolve => hanging.push(resolve))
                successes.push(save.key)
                return
            }
            if (reply !== "ok") throw Object.assign(new Error(reply.error), { status: reply.status })
            successes.push(save.key)
        },
    }
}

const SERVER = "http://server.test:43211"

type SharedState = { online: boolean, profileId: number | null, stored: string | null }

function setup(options: {
    script?: Reply[]
    stored?: string
    online?: boolean
    profileId?: number | null
    alreadyWatched?: (save: PendingCompletionSave) => Promise<boolean>
    /** Another tab's state: the same storage. */
    shared?: SharedState
    clock?: ReturnType<typeof fakeClock>
} = {}) {
    const clock = options.clock ?? fakeClock()
    const server = fakeServer(options.script)
    const state: SharedState = options.shared ?? {
        online: options.online ?? true,
        profileId: "profileId" in options ? options.profileId ?? null : 1,
        stored: options.stored ?? null,
    }
    const outcomes: [string, CompletionSaveOutcome][] = []
    const deps: CompletionSaveDeps = {
        load: () => state.stored,
        persist: (json) => {
            state.stored = json
        },
        send: server.send,
        canSend: save => state.online && save.serverUrl === SERVER && save.profileId === state.profileId,
        alreadyWatched: options.alreadyWatched,
        now: clock.now,
        setTimer: clock.setTimer,
        clearTimer: clock.clearTimer,
    }
    const queue = createCompletionSaveQueue(deps)
    queue.subscribe((save, outcome) => outcomes.push([save.key, outcome]))
    return { clock, server, state, outcomes, queue }
}

const episode = (episodeNumber = 5, profileId: number | null = 1) => ({
    serverUrl: SERVER,
    profileId,
    mediaId: 21,
    malId: 7,
    episodeNumber,
    totalEpisodes: 12,
})

describe("the watched saves are retried until the server confirms them", () => {
    it("waits 2 s, 5 s, 15 s, 30 s, then every 60 s", () => {
        expect([0, 1, 2, 3, 4, 5, 9].map(completionRetryDelayMs)).toEqual([2_000, 2_000, 5_000, 15_000, 30_000, 60_000, 60_000])
    })

    it("gives up only when the server refuses the request itself", () => {
        expect([undefined, 401, 403, 429, 500, 502, 503].map(isPermanentCompletionFailure)).toEqual(Array(7).fill(false))
        expect([400, 404, 409, 422].map(isPermanentCompletionFailure)).toEqual([true, true, true, true])
    })

    it("is saved after a failure and a retry, and only then", async () => {
        const { clock, server, outcomes, queue } = setup({ script: [{ status: 502, error: "Bad gateway" }] })
        const key = queue.save(episode())
        await settle()
        expect(server.calls).toHaveLength(1)
        expect(outcomes).toEqual([])
        expect(queue.isPending(key)).toBe(true)
        expect(clock.nextDelay()).toBe(2_000)

        await clock.advance(1_999)
        expect(server.calls).toHaveLength(1)
        await clock.advance(1)
        expect(server.calls).toHaveLength(2)
        expect(outcomes).toEqual([[key, "saved"]])
        expect(queue.isPending(key)).toBe(false)
    })

    it("sends a save waiting for its retry right away when the episode is left", async () => {
        const { clock, server, outcomes, queue } = setup({ script: [{ error: "Network Error" }] })
        const key = queue.save(episode())
        await settle()
        expect(clock.pendingTimers()).toBe(1)
        await queue.flush("left the episode")
        expect(server.calls).toHaveLength(2)
        expect(outcomes).toEqual([[key, "saved"]])
        expect(clock.pendingTimers()).toBe(0)
    })

    it("sends one request per episode when saves, flushes and retries meet", async () => {
        const { server, outcomes, queue } = setup({ script: ["hang"] })
        const key = queue.save(episode())
        queue.save(episode())
        void queue.flush("tab hidden")
        void queue.flush("back online")
        await settle()
        expect(server.calls).toHaveLength(1)
        server.release()
        await settle()
        expect(server.successes).toEqual([key])
        expect(outcomes).toEqual([[key, "saved"]])
    })

    it("keeps a save made offline and sends it once the browser is back online", async () => {
        const { server, state, outcomes, queue } = setup({ online: false })
        const key = queue.save(episode())
        await settle()
        expect(server.calls).toHaveLength(0)
        expect(parseCompletionQueue(state.stored).map(e => e.key)).toEqual([key])
        state.online = true
        await queue.flush("back online")
        expect(outcomes).toEqual([[key, "saved"]])
        expect(parseCompletionQueue(state.stored)).toEqual([])
    })

    it("drops the save when the server refuses it", async () => {
        const { server, outcomes, queue, clock } = setup({ script: [{ status: 404, error: "not found" }] })
        const key = queue.save(episode())
        await settle()
        expect(server.calls).toHaveLength(1)
        expect(outcomes).toEqual([[key, "dropped"]])
        expect(clock.pendingTimers()).toBe(0)
    })
})

describe("saves from an earlier page load", () => {
    const stored = (over: Partial<PendingCompletionSave> = {}) => JSON.stringify([{ ...episode(), createdAt: 1_000_000 - 60_000, attempts: 2, ...over }])

    it("are sent only as the same profile on the same server", async () => {
        const other = setup({ stored: stored(), profileId: 2 })
        await other.queue.flush("page load")
        expect(other.server.calls).toHaveLength(0)

        const same = setup({ stored: stored() })
        await same.queue.flush("page load")
        expect(same.server.calls).toHaveLength(1)
        expect(same.server.calls[0].attempts).toBe(3)
        expect(same.outcomes).toEqual([[completionSaveKey(episode()), "saved"]])
    })

    it("are dropped when the list already has the episode (watched since on another device)", async () => {
        const { server, outcomes, queue } = setup({ stored: stored(), alreadyWatched: async () => true })
        await queue.flush("page load")
        expect(server.calls).toHaveLength(0)
        expect(outcomes).toEqual([[completionSaveKey(episode()), "already-watched"]])
    })

    it("are given up after 7 days or 30 attempts", async () => {
        const old = setup({ stored: stored({ createdAt: 1_000_000 - COMPLETION_MAX_AGE_MS - 1 }) })
        await old.queue.flush("page load")
        expect(old.server.calls).toHaveLength(0)
        expect(parseCompletionQueue(old.state.stored)).toEqual([])

        const tried = setup({ stored: stored({ attempts: COMPLETION_MAX_ATTEMPTS }) })
        await tried.queue.flush("page load")
        expect(tried.server.calls).toHaveLength(0)
    })

    it("ignore broken storage", () => {
        expect(parseCompletionQueue("{")).toEqual([])
        expect(parseCompletionQueue(JSON.stringify([{ mediaId: "x" }]))).toEqual([])
    })
})

describe("marking the episode unwatched", () => {
    it("drops a save waiting for its retry", async () => {
        const { clock, server, outcomes, queue } = setup({ script: [{ status: 500, error: "boom" }] })
        const key = queue.save(episode())
        await settle()
        await queue.cancel(key)
        await clock.advance(120_000)
        expect(server.calls).toHaveLength(1)
        expect(outcomes).toEqual([[key, "cancelled"]])
        expect(queue.isPending(key)).toBe(false)
    })

    it("waits for a request already sent, so the lower progress reaches the server last", async () => {
        // Regression: an unmark while the automatic save is in flight must not be overtaken by it.
        const { server, outcomes, queue } = setup({ script: ["hang"] })
        const key = queue.save(episode())
        await settle()
        let cancelled = false
        const cancel = queue.cancel(key).then(() => {
            cancelled = true
        })
        await settle()
        expect(cancelled).toBe(false)
        server.release()
        await cancel
        expect(cancelled).toBe(true)
        // The request finished, but the cancelled save reports nothing more and isn't retried.
        expect(outcomes).toEqual([[key, "cancelled"]])
        expect(queue.isPending(key)).toBe(false)
    })
})

describe("the automatic save never moves the progress back", () => {
    it("is dropped when the list already has the episode (a rewatch of episode 3 with progress 10)", async () => {
        const listProgress = 10
        const { server, outcomes, queue } = setup({ alreadyWatched: async save => listProgress >= save.episodeNumber })
        const key = queue.save({ ...episode(3), auto: true })
        await settle()
        expect(server.calls).toHaveLength(0)
        expect(outcomes).toEqual([[key, "already-watched"]])
    })

    it("is checked before every retry, not only the first send", async () => {
        let listProgress = 2
        const { clock, server, outcomes, queue } = setup({
            script: [{ status: 503, error: "busy" }],
            alreadyWatched: async save => listProgress >= save.episodeNumber,
        })
        const key = queue.save({ ...episode(3), auto: true })
        await settle()
        expect(server.calls).toHaveLength(1)
        // Watched further on another device meanwhile.
        listProgress = 10
        await clock.advance(2_000)
        expect(server.calls).toHaveLength(1)
        expect(outcomes).toEqual([[key, "already-watched"]])
    })

    it("sends an explicit save (Mark as watched and continue) without asking", async () => {
        const { server, outcomes, queue } = setup({ alreadyWatched: async () => true })
        const key = queue.save(episode(3))
        await settle()
        expect(server.calls).toHaveLength(1)
        expect(outcomes).toEqual([[key, "saved"]])
    })
})

describe("the episode-row eye unmarking", () => {
    it("drops the queued saves of later episodes and waits for one already sent", async () => {
        const { server, outcomes, queue } = setup({ script: ["hang", { status: 500, error: "boom" }] })
        const seven = queue.save(episode(7))
        const eight = queue.save(episode(8))
        const three = queue.save(episode(3))
        await settle()
        let done = false
        const cancel = queue.cancelWhere(save => save.mediaId === 21 && save.episodeNumber > 6).then(() => {
            done = true
        })
        await settle()
        // Episode 7's request is still out: the unmark waits for it.
        expect(done).toBe(false)
        server.release()
        await cancel
        expect(queue.isPending(seven)).toBe(false)
        expect(queue.isPending(eight)).toBe(false)
        expect(outcomes).toContainEqual([seven, "cancelled"])
        expect(outcomes).toContainEqual([eight, "cancelled"])
        expect(outcomes.find(([key]) => key === three)?.[1]).toBe("saved")
    })
})

describe("two tabs share the stored queue", () => {
    it("never write back a save the other tab sent", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save(episode(5))
        // Tab B loads the stored queue (with episode 5) on its first use.
        expect(tabB.queue.pending().map(e => e.key)).toEqual([x])
        tabA.state.online = true
        await tabA.queue.flush("back online")
        expect(tabA.outcomes).toEqual([[x, "saved"]])
        // Tab B saves another episode: episode 5 must not come back.
        tabA.state.online = false
        const y = tabB.queue.save(episode(6))
        expect(parseCompletionQueue(tabA.state.stored).map(e => e.key)).toEqual([y])
    })

    it("forget what the other tab sent or cancelled on sync", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save(episode(5))
        expect(tabB.queue.isPending(x)).toBe(true)
        await tabA.queue.cancel(x)
        tabB.queue.sync()
        expect(tabB.queue.isPending(x)).toBe(false)
        tabA.state.online = true
        await tabB.queue.flush("back online")
        expect(tabB.server.calls).toHaveLength(0)
    })

    it("cancel the other tab's stored saves too", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        tabA.queue.save(episode(8))
        await tabB.queue.cancelWhere(save => save.episodeNumber > 6)
        expect(parseCompletionQueue(tabA.state.stored)).toEqual([])
    })
})

describe("the list can't be read for an automatic save", () => {
    it("keeps the save and retries instead of sending it blind, then drops it once the list says watched", async () => {
        let listReadable = false
        const { clock, server, outcomes, queue } = setup({
            alreadyWatched: async () => {
                if (!listReadable) throw Object.assign(new Error("Bad gateway"), { status: 502 })
                return true
            },
        })
        const key = queue.save({ ...episode(3), auto: true })
        await settle()
        expect(server.calls).toHaveLength(0)
        expect(queue.isPending(key)).toBe(true)
        expect(outcomes).toEqual([])
        listReadable = true
        await clock.advance(2_000)
        expect(server.calls).toHaveLength(0)
        expect(outcomes).toEqual([[key, "already-watched"]])
    })
})

describe("two tabs and requests in flight", () => {
    it("a request still out when another tab cancels the save is neither stored again nor retried", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, script: ["hang"] })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save(episode(5))
        await settle()
        expect(tabA.server.calls).toHaveLength(1)
        // Tab B cancels it while tab A's request is out; tab A hears the storage change.
        expect(tabB.queue.isPending(x)).toBe(true)
        await tabB.queue.cancel(x)
        tabA.queue.sync()
        expect(tabA.queue.isPending(x)).toBe(false)
        tabA.server.release()
        await settle()
        await clock.advance(120_000)
        expect(parseCompletionQueue(tabA.state.stored)).toEqual([])
        expect(tabA.server.calls).toHaveLength(1)
        expect(tabA.outcomes).toEqual([])
    })

    it("a tab that missed the other's cancel doesn't send or store the save", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save(episode(5))
        expect(tabB.queue.isPending(x)).toBe(true)
        await tabA.queue.cancel(x)
        // No storage event yet in tab B.
        tabA.state.online = true
        await tabB.queue.flush("back online")
        expect(tabB.server.calls).toHaveLength(0)
        expect(tabB.queue.isPending(x)).toBe(false)
        expect(parseCompletionQueue(tabA.state.stored)).toEqual([])
    })

    it("a save lost by two tabs writing at once is written back by the tab that holds it", () => {
        const { state, queue } = setup({ online: false })
        const x = queue.save(episode(5))
        // The other tab's write, read before this one, overwrote it: no tombstone.
        state.stored = JSON.stringify({ entries: [], removed: {} })
        queue.sync()
        expect(queue.isPending(x)).toBe(true)
        expect(parseCompletionQueue(state.stored).map(e => e.key)).toEqual([x])
    })

    it("an episode saved again after it was sent is a new save", async () => {
        const { clock, server, outcomes, queue } = setup()
        const x = queue.save(episode(5))
        await settle()
        expect(outcomes).toEqual([[x, "saved"]])
        await clock.advance(1_000)
        queue.save(episode(5))
        await settle()
        expect(server.calls).toHaveLength(2)
        expect(outcomes).toEqual([[x, "saved"], [x, "saved"]])
    })
})

describe("third review", () => {
    it("an explicit save of an episode another tab cancelled (not seen yet) is still saved", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save({ ...episode(5), auto: true })
        expect(tabB.queue.isPending(x)).toBe(true)
        await tabA.queue.cancel(x)
        // Tab B hasn't heard the cancel; the user now asks for this episode explicitly there.
        tabA.state.online = true
        tabB.queue.save(episode(5))
        await settle()
        expect(tabB.server.calls).toHaveLength(1)
        expect(tabB.outcomes).toEqual([[x, "saved"]])
    })

    it("an auto save another tab cancelled isn't brought back by saving it again automatically", async () => {
        const clock = fakeClock()
        const tabA = setup({ clock, online: false })
        const tabB = setup({ clock, shared: tabA.state })
        const x = tabA.queue.save({ ...episode(5), auto: true })
        expect(tabB.queue.isPending(x)).toBe(true)
        await tabA.queue.cancel(x)
        tabA.state.online = true
        tabB.queue.save({ ...episode(5), auto: true })
        await settle()
        expect(tabB.server.calls).toHaveLength(0)
        expect(parseCompletionQueue(tabA.state.stored)).toEqual([])
    })

    it("doesn't write back saves missing from a queue stored in the old format (an older tab wrote it)", () => {
        const { state, queue } = setup({ online: false })
        const x = queue.save(episode(5))
        // An older tab rewrote the queue as a plain list, without this save and without tombstones.
        state.stored = JSON.stringify([])
        queue.sync()
        expect(parseCompletionQueue(state.stored)).toEqual([])
        // Still held here, and sent by this tab as usual.
        expect(queue.isPending(x)).toBe(true)
    })

    it("reads a queue stored in the old format", async () => {
        const stored = JSON.stringify([{ ...episode(5), createdAt: 1_000_000 - 60_000, attempts: 1 }])
        const { server, queue } = setup({ stored })
        await queue.flush("page load")
        expect(server.calls).toHaveLength(1)
    })
})
