import { createStore } from "jotai"
import { afterEach, describe, expect, it, vi } from "vitest"
import {
    applyLoadedTimeZone,
    chooseTimeZoneAtom,
    enterProfileTimeZone,
    LOCAL_TIME_ZONE_KEY,
    readLocalTimeZone,
    timeZoneSettingAtom,
    writeLocalTimeZone,
} from "./profile-time-zone"

/** What ProfilePlayerPrefsSync does on entering a profile and when its preferences arrive. */
function enterAndLoad(store: ReturnType<typeof createStore>, saved: unknown) {
    const load = enterProfileTimeZone(store)
    return applyLoadedTimeZone(store, load, saved)
}

function memoryStorage(initial: Record<string, string> = {}) {
    const data = new Map(Object.entries(initial))
    return {
        data,
        getItem: (key: string) => data.get(key) ?? null,
        setItem: (key: string, value: string) => void data.set(key, value),
    }
}

describe("the time zone per profile, in one tab", () => {
    it("a profile switch shows the new profile's zone, never the previous one's", () => {
        const store = createStore()
        enterAndLoad(store, "Asia/Tokyo")
        expect(store.get(timeZoneSettingAtom)).toBe("Asia/Tokyo")

        // Switch to a profile without a choice: Automatic as soon as it is entered...
        const load = enterProfileTimeZone(store)
        expect(store.get(timeZoneSettingAtom)).toBe("")
        // ...and still Automatic once its preferences say nothing.
        expect(applyLoadedTimeZone(store, load, undefined)).toEqual({ value: "", server: "", keptChoice: false, save: undefined })

        enterAndLoad(store, "America/Santo_Domingo")
        expect(store.get(timeZoneSettingAtom)).toBe("America/Santo_Domingo")
    })

    it("a failed load stays on Automatic instead of the previous profile's zone", () => {
        const store = createStore()
        enterAndLoad(store, "Asia/Tokyo")
        enterProfileTimeZone(store) // the next profile's load then fails: nothing else happens
        expect(store.get(timeZoneSettingAtom)).toBe("")
    })

    it("a zone picked while the preferences load is kept, and the caller saves it", () => {
        const store = createStore()
        const load = enterProfileTimeZone(store)
        store.set(chooseTimeZoneAtom, "Europe/Madrid")
        const result = applyLoadedTimeZone(store, load, "Asia/Tokyo")
        expect(result).toEqual({ value: "Europe/Madrid", server: "Asia/Tokyo", keptChoice: true, save: "Europe/Madrid" })
        expect(store.get(timeZoneSettingAtom)).toBe("Europe/Madrid")

        // Choosing Automatic during the load counts too.
        const load2 = enterProfileTimeZone(store)
        store.set(chooseTimeZoneAtom, "")
        expect(applyLoadedTimeZone(store, load2, "Asia/Tokyo")).toMatchObject({ value: "", keptChoice: true, save: "" })
    })

    it("a zone picked during a new profile's first load is saved (the profile has nothing yet)", () => {
        const store = createStore()
        const load = enterProfileTimeZone(store)
        store.set(chooseTimeZoneAtom, "Asia/Tokyo")
        expect(applyLoadedTimeZone(store, load, undefined)).toEqual({ value: "Asia/Tokyo", server: "", keptChoice: true, save: "Asia/Tokyo" })
        // Even Automatic is written, so the new profile has a value of its own.
        const load2 = enterProfileTimeZone(store)
        store.set(chooseTimeZoneAtom, "")
        expect(applyLoadedTimeZone(store, load2, undefined)).toMatchObject({ save: "" })
    })

    it("nothing to save when the pick equals the profile's zone or nothing was picked", () => {
        const store = createStore()
        const load = enterProfileTimeZone(store)
        store.set(chooseTimeZoneAtom, "Asia/Tokyo")
        expect(applyLoadedTimeZone(store, load, "Asia/Tokyo")).toMatchObject({ keptChoice: true, save: undefined })
        expect(enterAndLoad(store, "Asia/Tokyo").save).toBeUndefined()
    })

    it("a non-string saved value is Automatic", () => {
        const store = createStore()
        expect(enterAndLoad(store, 42)).toMatchObject({ value: "", server: "" })
    })
})

describe("two tabs on two profiles", () => {
    afterEach(() => {
        vi.unstubAllGlobals()
    })

    it("a change in one tab doesn't reach the other, and nothing listens to or writes localStorage", () => {
        const listeners: string[] = []
        const storage = memoryStorage()
        vi.stubGlobal("window", { localStorage: storage, addEventListener: (type: string) => listeners.push(type), removeEventListener: () => undefined })
        vi.stubGlobal("localStorage", storage)

        const anaTab = createStore()
        const brunoTab = createStore()
        const seen: string[] = []
        anaTab.sub(timeZoneSettingAtom, () => undefined)
        brunoTab.sub(timeZoneSettingAtom, () => seen.push(brunoTab.get(timeZoneSettingAtom)))
        enterAndLoad(anaTab, "")
        enterAndLoad(brunoTab, "America/Santo_Domingo")

        anaTab.set(chooseTimeZoneAtom, "Asia/Tokyo")

        expect(anaTab.get(timeZoneSettingAtom)).toBe("Asia/Tokyo")
        expect(brunoTab.get(timeZoneSettingAtom)).toBe("America/Santo_Domingo")
        expect(seen).not.toContain("Asia/Tokyo")
        expect(listeners).not.toContain("storage")
        expect(storage.data.size).toBe(0)
    })
})

describe("the copy of a server without profiles", () => {
    it("reads and writes one key, and survives broken storage", () => {
        const storage = memoryStorage()
        expect(readLocalTimeZone(storage)).toBe("")
        writeLocalTimeZone("Asia/Tokyo", storage)
        expect(storage.data.get(LOCAL_TIME_ZONE_KEY)).toBe("\"Asia/Tokyo\"")
        expect(readLocalTimeZone(storage)).toBe("Asia/Tokyo")
        expect(readLocalTimeZone(memoryStorage({ [LOCAL_TIME_ZONE_KEY]: "not json" }))).toBe("")
        expect(readLocalTimeZone(memoryStorage({ [LOCAL_TIME_ZONE_KEY]: "42" }))).toBe("")
        expect(readLocalTimeZone(null)).toBe("")
        const broken = { getItem: () => { throw new Error("denied") }, setItem: () => { throw new Error("full") } }
        expect(readLocalTimeZone(broken)).toBe("")
        expect(() => writeLocalTimeZone("UTC", broken)).not.toThrow()
    })
})
