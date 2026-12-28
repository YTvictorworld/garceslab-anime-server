import { MutationObserver, QueryClient } from "@tanstack/react-query"
import { describe, expect, it } from "vitest"
import { backoffDelay, singleFlight, untilSettled } from "./single-flight"

describe("one request of a kind at a time", () => {
    it("drops a call made while the first runs, and allows the next after it", async () => {
        const f = singleFlight()
        let release!: () => void
        let calls = 0
        const first = f.run(() => { calls++; return new Promise<void>(r => { release = r }) })
        expect(f.busy).toBe(true)
        expect(await f.run(async () => { calls++ })).toBe(false)
        release()
        expect(await first).toBe(true)
        expect(f.busy).toBe(false)
        expect(await f.run(async () => { calls++ })).toBe(true)
        expect(calls).toBe(2)
    })

    it("a failure frees it too", async () => {
        const f = singleFlight()
        await expect(f.run(async () => { throw new Error("x") })).rejects.toThrow("x")
        expect(f.busy).toBe(false)
    })
})

describe("retries wait longer each time, up to 30 s", () => {
    it("doubles from 2 s", () => {
        expect([0, 1, 2, 3, 4, 5, 10].map(backoffDelay)).toEqual([2000, 4000, 8000, 16000, 30000, 30000, 30000])
    })
})

// #376 review: the debrid start's one-start-at-a-time guard waited for the call's own onSettled,
// which React Query skips once another call of the same mutation hook starts meanwhile (the
// player's "open externally" action calls it directly): the guard then stayed busy and no start
// went out any more. It waits for the call's promise now.
describe("a start waits for its request's own end", () => {
    function mutation() {
        const client = new QueryClient()
        const pending: Array<{ resolve: (v: boolean) => void, reject: (e: Error) => void }> = []
        const observer = new MutationObserver<boolean, Error, number>(client, {
            mutationFn: () => new Promise<boolean>((resolve, reject) => { pending.push({ resolve, reject }) }),
        })
        return { observer, pending }
    }

    it("is freed even when another call of the same hook skips its callbacks", async () => {
        const { observer, pending } = mutation()
        const flight = singleFlight()
        let ownSettled = false
        let ended = false
        const start = flight.run(() => untilSettled(() => observer.mutate(1, { onSettled: () => { ownSettled = true } }), () => { ended = true }))
        await Promise.resolve()
        expect(flight.busy).toBe(true)
        // "Open externally" runs the same mutation directly while the start is in flight.
        void observer.mutate(2).catch(() => {})
        await Promise.resolve()
        pending[0].resolve(true)
        pending[1].resolve(true)
        expect(await start).toBe(true)
        expect(flight.busy).toBe(false)
        expect(ended).toBe(true)
        // What the old guard waited for never came.
        expect(ownSettled).toBe(false)
    })

    it("a failed request frees it too, without throwing", async () => {
        const { observer, pending } = mutation()
        const flight = singleFlight()
        let ended = false
        const start = flight.run(() => untilSettled(() => observer.mutate(1), () => { ended = true }))
        await Promise.resolve()
        pending[0].reject(new Error("no torrents found"))
        expect(await start).toBe(true)
        expect(flight.busy).toBe(false)
        expect(ended).toBe(true)
    })
})
