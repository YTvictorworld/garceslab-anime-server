import { describe, expect, it } from "vitest"
import { singleFlight } from "./single-flight"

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
