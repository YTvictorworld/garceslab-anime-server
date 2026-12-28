import { afterEach, describe, expect, it } from "vitest"
import { followsOtherTabs, holdProfileTab, unlessProfileTab } from "./other-tabs"

describe("other tabs' player settings (#390)", () => {
    let releases: (() => void)[] = []
    afterEach(() => {
        releases.forEach(release => release())
        releases = []
    })

    function fakeSubscribe() {
        let listener: ((value: number) => void) | null = null
        const subscribe = (_key: string, callback: (value: number) => void) => {
            listener = callback
            return () => void (listener = null)
        }
        return { subscribe, otherTabWrites: (value: number) => listener?.(value) }
    }

    it("without a profile, a change in another tab is followed (as in Seanime)", () => {
        const fake = fakeSubscribe()
        const seen: number[] = []
        unlessProfileTab(fake.subscribe)("k", v => seen.push(v), 0)
        fake.otherTabWrites(1)
        expect(followsOtherTabs()).toBe(true)
        expect(seen).toEqual([1])
    })

    it("while this tab is on a profile, another tab's change doesn't reach it (so it isn't saved into this profile)", () => {
        const fake = fakeSubscribe()
        const seen: number[] = []
        unlessProfileTab(fake.subscribe)("k", v => seen.push(v), 0)
        const release = holdProfileTab()
        releases.push(release)
        fake.otherTabWrites(1)
        expect(seen).toEqual([])

        // Leaving the profile (the sync stops): followed again; releasing twice counts once.
        release()
        release()
        fake.otherTabWrites(2)
        expect(seen).toEqual([2])
    })

    it("a profile switch (the old sync stops after the new one starts) keeps ignoring other tabs", () => {
        const first = holdProfileTab()
        const second = holdProfileTab()
        releases.push(second)
        first()
        expect(followsOtherTabs()).toBe(false)
    })
})
