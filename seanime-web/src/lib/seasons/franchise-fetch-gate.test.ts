import { describe, expect, it } from "vitest"
import { CONCURRENT_FETCHES, franchiseFetchGates, type RelationsQueryState } from "./franchise-fetch-gate"

const states = (map: Record<number, RelationsQueryState>) => (id: number) => map[id]
const running = (gates: ReturnType<typeof franchiseFetchGates>) => gates.filter(gate => gate.enabled && !gate.done).map(gate => gate.id)

describe("the seasons row's requests", () => {
    it("asks for two entries at a time", () => {
        expect(CONCURRENT_FETCHES).toBe(2)
        expect(running(franchiseFetchGates([1, 2, 3, 4, 5], states({})))).toEqual([1, 2])
    })

    it("each answer lets the next entry go", () => {
        const gates = franchiseFetchGates([1, 2, 3, 4, 5], states({ 1: { hasData: true, failed: false } }))
        expect(running(gates)).toEqual([2, 3])
        expect(gates[0]).toEqual({ id: 1, done: true, enabled: true })
    })

    it("a failed entry counts as done and doesn't hold the next ones back", () => {
        const gates = franchiseFetchGates([1, 2, 3, 4], states({ 1: { hasData: false, failed: true }, 2: { hasData: false, failed: true } }))
        expect(gates.slice(0, 2).every(gate => gate.done)).toBe(true)
        expect(running(gates)).toEqual([3, 4])
    })

    it("nothing runs while the row is off", () => {
        expect(franchiseFetchGates([1, 2], states({}), { enabled: false }).some(gate => gate.enabled)).toBe(false)
    })
})
