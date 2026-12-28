import { afterEach, describe, expect, it } from "vitest"
import { followsOtherTabs, holdProfileTab, onValueFromProfileTab, quietly, setPlayerSettingsChannelForTests, withProfileTabs } from "./other-tabs"

/** One browser's tabs: each tab's channel delivers to the other tabs' listeners. */
function fakeBrowser() {
    const listeners: { tab: number, fn: (e: MessageEvent) => void }[] = []
    const channelOf = (tab: number) => ({
        postMessage: (data: unknown) => listeners.filter(l => l.tab !== tab).forEach(l => l.fn({ data } as MessageEvent)),
        addEventListener: (_: string, fn: any) => void listeners.push({ tab, fn }),
        removeEventListener: (_: string, fn: any) => {
            const i = listeners.findIndex(l => l.fn === fn)
            if (i >= 0) listeners.splice(i, 1)
        },
    })
    return { channelOf }
}

/** A storage whose `storage` events the test fires by hand. */
function fakeStorage() {
    let storageListener: ((value: number) => void) | null = null
    const written: number[] = []
    return {
        storage: {
            setItem: (_key: string, value: number) => void written.push(value),
            subscribe: (_key: string, callback: (value: number) => void) => {
                storageListener = callback
                return () => void (storageListener = null)
            },
        },
        storageEvent: (value: number) => storageListener?.(value),
        written,
    }
}

describe("other tabs' player settings (#390)", () => {
    let releases: (() => void)[] = []
    afterEach(() => {
        releases.forEach(release => release())
        releases = []
        setPlayerSettingsChannelForTests(undefined)
    })
    const hold = (profileId: number) => {
        const release = holdProfileTab(profileId)
        releases.push(release)
        return release
    }

    it("without a profile, a change in another tab is followed (as in Seanime)", () => {
        setPlayerSettingsChannelForTests(null)
        const fake = fakeStorage()
        const seen: number[] = []
        withProfileTabs(fake.storage).subscribe!("k", v => seen.push(v), 0)
        fake.storageEvent(1)
        expect(followsOtherTabs()).toBe(true)
        expect(seen).toEqual([1])
    })

    it("on a profile, another profile's tab doesn't reach this tab, a tab on the same profile does", () => {
        // Module state is per page, so "this tab" holds the profile and the writes come from a
        // second tab's channel, as another page would send them.
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const fake = fakeStorage()
        const seen: number[] = []
        withProfileTabs(fake.storage).subscribe!("k", v => seen.push(v), 0)
        hold(7)

        fake.storageEvent(1) // a `storage` event: it doesn't say which profile wrote
        browser.channelOf(2).postMessage({ key: "k", profileId: 8, value: 2 })
        expect(seen).toEqual([])

        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: 3 })
        browser.channelOf(2).postMessage({ key: "other", profileId: 7, value: 4 })
        expect(seen).toEqual([3])
    })

    it("a write in a tab on a profile is announced with that profile", () => {
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const received: unknown[] = []
        browser.channelOf(2).addEventListener("message", (e: MessageEvent) => received.push(e.data))
        const fake = fakeStorage()
        const storage = withProfileTabs(fake.storage)

        storage.setItem("k", 1) // no profile: storage only
        hold(7)
        storage.setItem("k", 2)
        expect(fake.written).toEqual([1, 2])
        expect(received).toEqual([{ key: "k", profileId: 7, value: 2 }])
    })

    it("received values go through normalize, and invalid ones are dropped", () => {
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const fake = fakeStorage()
        const seen: number[] = []
        withProfileTabs(fake.storage, v => typeof v === "number" ? v * 10 : null).subscribe!("k", v => seen.push(v), 0)
        hold(7)
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: "x" })
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: 2 })
        expect(seen).toEqual([20])
    })

    it("a profile switch (the old sync stops after the new one starts) uses the new profile", () => {
        const first = holdProfileTab(7)
        hold(8)
        first()
        expect(followsOtherTabs()).toBe(false)
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const fake = fakeStorage()
        const seen: number[] = []
        withProfileTabs(fake.storage).subscribe!("k", v => seen.push(v), 0)
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: 1 })
        browser.channelOf(2).postMessage({ key: "k", profileId: 8, value: 2 })
        expect(seen).toEqual([2])
    })

    it("values loaded from the profile aren't announced: they could cancel another tab's change (second review, L-a)", () => {
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const received: unknown[] = []
        browser.channelOf(2).addEventListener("message", (e: MessageEvent) => received.push(e.data))
        const fake = fakeStorage()
        const storage = withProfileTabs(fake.storage)
        hold(7)
        quietly(() => storage.setItem("k", 1))
        expect(fake.written).toEqual([1])
        expect(received).toEqual([])
        storage.setItem("k", 2)
        expect(received).toEqual([{ key: "k", profileId: 7, value: 2 }])
    })

    it("a tab is told about a value from another tab before taking it, so it doesn't save it again (second review, L-b)", () => {
        const browser = fakeBrowser()
        setPlayerSettingsChannelForTests(browser.channelOf(1))
        const fake = fakeStorage()
        const events: string[] = []
        withProfileTabs(fake.storage, v => typeof v === "number" ? v : null).subscribe!("k", v => events.push(`took ${v}`), 0)
        const stop = onValueFromProfileTab((key, value) => events.push(`told ${key}=${value}`))
        hold(7)
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: 3 })
        browser.channelOf(2).postMessage({ key: "k", profileId: 8, value: 4 })
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: "bad" })
        stop()
        browser.channelOf(2).postMessage({ key: "k", profileId: 7, value: 5 })
        expect(events).toEqual(["told k=3", "took 3", "took 5"])
    })
})
