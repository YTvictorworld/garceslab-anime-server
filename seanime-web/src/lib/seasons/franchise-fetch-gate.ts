/**
 * Garceslab Anime: which of the seasons row's relation requests may run now (ported from the TV's
 * use-anime-franchise.ts). Only the first `limit` entries still missing are fetched; each answer
 * re-renders and lets the next one go. A failed entry counts as done (a dead end, not a retry
 * loop), so it never holds the next ones back. Pure, unit-tested in franchise-fetch-gate.test.ts.
 */

/** Entries fetched at once while walking the chain: a short trickle, not a burst. */
export const CONCURRENT_FETCHES = 2

export type RelationsQueryState = { hasData: boolean, failed: boolean } | undefined

export type FranchiseFetchGate = { id: number, done: boolean, enabled: boolean }

export function franchiseFetchGates(
    plan: readonly number[],
    stateOf: (id: number) => RelationsQueryState,
    { enabled = true, limit = CONCURRENT_FETCHES }: { enabled?: boolean, limit?: number } = {},
): FranchiseFetchGate[] {
    let pending = 0
    return plan.map(id => {
        const state = stateOf(id)
        const done = !!state && (state.hasData || state.failed)
        if (!done) pending++
        return { id, done, enabled: enabled && (done || pending <= limit) }
    })
}
