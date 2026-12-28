import { atom } from "jotai"

/**
 * Garceslab Anime: where the Time zone setting lives in the browser
 * (docs/features/web-seasons-and-time-zone.md).
 *
 * Profiles are per tab (the profile token is in sessionStorage), so the setting
 * is kept **in memory**, in this tab only: one localStorage key would be shared
 * by every tab, and a change in a tab on profile A would reach a tab on profile
 * B and be saved into B's preferences. ProfilePlayerPrefsSync loads it from the
 * profile and saves it back. Only a server without profiles keeps a copy in
 * localStorage (readLocalTimeZone / writeLocalTimeZone), read once, with no
 * cross-tab listener.
 *
 * Pure (jotai atoms and functions on a store), unit-tested in
 * profile-time-zone.test.ts.
 */

/** The saved setting: an IANA name, or "" for Automatic. In memory, this tab only. */
export const timeZoneSettingAtom = atom("")

/** How many times the viewer changed the setting in this tab. */
export const timeZoneEditsAtom = atom(0)

/** The viewer's choice (Settings, the Schedule's options): sets it and counts the edit. */
export const chooseTimeZoneAtom = atom(null, (get, set, zone: string) => {
    set(timeZoneSettingAtom, zone)
    set(timeZoneEditsAtom, get(timeZoneEditsAtom) + 1)
})

type Store = {
    get: <V>(a: import("jotai").Atom<V>) => V
    set: (a: typeof timeZoneSettingAtom, value: string) => void
}

export type ProfileTimeZoneLoad = { editsAtStart: number }

/**
 * A profile was entered: back to Automatic until its preferences arrive (never
 * the previous profile's zone, also when the load fails).
 */
export function enterProfileTimeZone(store: Store): ProfileTimeZoneLoad {
    store.set(timeZoneSettingAtom, "")
    return { editsAtStart: store.get(timeZoneEditsAtom) }
}

/**
 * The profile's preferences arrived. Its saved zone applies, unless the viewer
 * chose one while they were loading: that choice is kept, and `save` is the
 * value the caller must send to the profile (undefined when nothing to save).
 * `server` is what the profile has saved ("" when nothing).
 */
export function applyLoadedTimeZone(store: Store, load: ProfileTimeZoneLoad, saved: unknown): {
    value: string,
    server: string,
    keptChoice: boolean,
    save: string | undefined
} {
    const server = typeof saved === "string" ? saved : ""
    if (store.get(timeZoneEditsAtom) !== load.editsAtStart) {
        const value = store.get(timeZoneSettingAtom)
        return { value, server, keptChoice: true, save: value !== server || typeof saved !== "string" ? value : undefined }
    }
    store.set(timeZoneSettingAtom, server)
    return { value: server, server, keptChoice: false, save: undefined }
}

/** The localStorage key of the copy kept when the server has no profiles. */
export const LOCAL_TIME_ZONE_KEY = "garceslab-time-zone"

type KeyValueStorage = Pick<Storage, "getItem" | "setItem">

function localStorageOrNull(): KeyValueStorage | null {
    try {
        return typeof localStorage === "undefined" ? null : localStorage
    }
    catch {
        return null
    }
}

/** The copy of a server without profiles ("" when none or unreadable). */
export function readLocalTimeZone(storage: KeyValueStorage | null = localStorageOrNull()): string {
    try {
        const raw = storage?.getItem(LOCAL_TIME_ZONE_KEY)
        if (!raw) return ""
        const value = JSON.parse(raw)
        return typeof value === "string" ? value : ""
    }
    catch {
        return ""
    }
}

export function writeLocalTimeZone(value: string, storage: KeyValueStorage | null = localStorageOrNull()) {
    try {
        storage?.setItem(LOCAL_TIME_ZONE_KEY, JSON.stringify(value))
    }
    catch {
        // Private mode or storage full: the setting lasts until the tab closes.
    }
}
