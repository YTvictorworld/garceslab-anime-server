import { createJSONStorage } from "jotai/utils"

/**
 * Garceslab Anime (#390): whether the player settings kept in localStorage follow the changes
 * made in other tabs of this browser.
 *
 * Profiles are chosen per tab, but localStorage is one for the whole browser. With profiles on,
 * a change in a tab on profile A would reach a tab on profile B through the `storage` event, and
 * B's tab would then save it into B's profile (and, for the settings shared with the TV, #393,
 * onto B's TV). So while a profile's preferences are synced in this tab (ProfilePlayerPrefsSync),
 * other tabs' changes are not followed: each tab keeps its own profile's values, loaded from the
 * profile. Without profiles nothing changes: the browser's tabs stay in step, as in Seanime.
 * (jotai also reads localStorage again when an atom is mounted; ProfilePlayerPrefsSync uses both
 * player settings atoms for as long as it runs, so they stay mounted and that read happens only
 * on entering the profile, before the profile's own values are loaded over it.)
 *
 * Pure (a module flag and storage wrappers), unit-tested in other-tabs.test.ts.
 */

let profileTabs = 0

/** A profile's preferences are synced in this tab; call the returned function when that stops. */
export function holdProfileTab(): () => void {
    profileTabs++
    let released = false
    return () => {
        if (released) return
        released = true
        profileTabs--
    }
}

/** Whether changes made in other tabs are followed (false while a profile is synced here). */
export function followsOtherTabs(): boolean {
    return profileTabs === 0
}

type Subscribe<V> = (key: string, callback: (value: V) => void, initialValue: V) => (() => void) | undefined

/** A storage subscription that ignores other tabs' changes while followsOtherTabs() is false. */
export function unlessProfileTab<V>(subscribe: Subscribe<V>): Subscribe<V> {
    return (key, callback, initialValue) => subscribe(key, value => {
        if (followsOtherTabs()) callback(value)
    }, initialValue)
}

/** jotai's JSON localStorage, following other tabs only without a profile (see above). */
export function playerSettingsStorage<V>() {
    const storage = createJSONStorage<V>(() => localStorage)
    if (storage.subscribe) storage.subscribe = unlessProfileTab(storage.subscribe)
    return storage
}
