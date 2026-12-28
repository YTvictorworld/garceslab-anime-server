import { createJSONStorage } from "jotai/utils"

/**
 * Garceslab Anime (#390): which other tabs' changes the player settings kept in localStorage
 * follow.
 *
 * Profiles are chosen per tab, but localStorage is one for the whole browser. With profiles on,
 * a change in a tab on profile A would reach a tab on profile B through the `storage` event, and
 * B's tab would then save it into B's profile (and, for the settings shared with the TV, #393,
 * onto B's TV). So while a profile's preferences are synced in this tab (ProfilePlayerPrefsSync):
 *
 * - the `storage` events (which don't say which profile wrote) are ignored;
 * - each write is also announced on a BroadcastChannel with the tab's profile, and only tabs on
 *   the **same** profile take it. Tabs on one profile stay in step, which matters because the web
 *   section is saved as whole objects: a tab that missed another's change would save its old
 *   copy over it.
 *
 * Values a tab loads from the profile (entering it) are not announced: the other tabs on the
 * profile have them already, and announcing them could cancel a change another tab is about to
 * save (quietly). A tab that takes another's value is told first (onValueFromProfileTab), so it
 * counts it as saved instead of saving it again over a change made in between (on the TV).
 *
 * Without profiles nothing changes: every tab follows the `storage` events, as in Seanime.
 * (jotai also reads localStorage again when an atom is mounted; ProfilePlayerPrefsSync uses both
 * player settings atoms for as long as it runs, so they stay mounted and that read happens only
 * on entering the profile, before the profile's own values are loaded over it.)
 *
 * Unit-tested in other-tabs.test.ts.
 */

const CHANNEL_NAME = "garceslab-player-settings"

type Message = { key: string, profileId: number, value: unknown }

type Hold = { profileId: number }
const holds: Hold[] = []

/** The profile whose preferences are synced in this tab (the latest held), or null. */
export function currentProfileTab(): number | null {
    return holds.length > 0 ? holds[holds.length - 1].profileId : null
}

/** A profile's preferences are synced in this tab; call the returned function when that stops. */
export function holdProfileTab(profileId: number): () => void {
    const hold = { profileId }
    holds.push(hold)
    return () => {
        const i = holds.indexOf(hold)
        if (i >= 0) holds.splice(i, 1)
    }
}

let quiet = 0

/** Runs fn without announcing its writes to the other tabs (values loaded from the profile). */
export function quietly(fn: () => void) {
    quiet++
    try {
        fn()
    }
    finally {
        quiet--
    }
}

type ReceivedListener = (key: string, value: unknown) => void
const receivedListeners = new Set<ReceivedListener>()

/**
 * Called with a value another tab on this profile wrote, just before this tab takes it: the
 * profile has it already, so this tab must not save it again.
 */
export function onValueFromProfileTab(listener: ReceivedListener): () => void {
    receivedListeners.add(listener)
    return () => void receivedListeners.delete(listener)
}

/** Whether other tabs' `storage` events are followed (only without a profile in this tab). */
export function followsOtherTabs(): boolean {
    return currentProfileTab() === null
}

type Channel = Pick<BroadcastChannel, "postMessage" | "addEventListener" | "removeEventListener">

let channel: Channel | null | undefined

function sharedChannel(): Channel | null {
    if (channel === undefined) {
        try {
            channel = typeof BroadcastChannel === "undefined" ? null : new BroadcastChannel(CHANNEL_NAME)
        }
        catch {
            channel = null
        }
    }
    return channel
}

/** Tests: use this channel (null: none) instead of the browser's. */
export function setPlayerSettingsChannelForTests(next: Channel | null | undefined) {
    channel = next
}

type Subscribe<V> = (key: string, callback: (value: V) => void, initialValue: V) => (() => void) | undefined

type SyncedStorage<V> = {
    setItem: (key: string, value: V) => unknown
    subscribe?: Subscribe<V>
}

/**
 * The storage with the rules above: `storage` events followed only without a profile in this tab,
 * writes announced to the tabs on the same profile. `normalize` turns a received value into the
 * atom's (null: ignore it).
 */
export function withProfileTabs<V, S extends SyncedStorage<V>>(storage: S, normalize: (value: unknown) => V | null = v => v as V): S {
    const setItem = storage.setItem.bind(storage)
    const subscribe = storage.subscribe?.bind(storage)
    return {
        ...storage,
        setItem: (key: string, value: V) => {
            const ret = setItem(key, value)
            const profileId = currentProfileTab()
            if (profileId !== null && quiet === 0) {
                try {
                    sharedChannel()?.postMessage({ key, profileId, value } satisfies Message)
                }
                catch {
                    // A value that can't be cloned: the other tabs load it with the profile.
                }
            }
            return ret
        },
        subscribe: (key: string, callback: (value: V) => void, initialValue: V) => {
            const unsubscribeStorage = subscribe?.(key, value => {
                if (followsOtherTabs()) callback(value)
            }, initialValue)
            const ch = sharedChannel()
            const onMessage = (e: MessageEvent) => {
                const msg = e.data as Partial<Message> | null
                if (!msg || msg.key !== key) return
                const profileId = currentProfileTab()
                if (profileId === null || msg.profileId !== profileId) return
                const value = normalize(msg.value)
                if (value === null) return
                receivedListeners.forEach(listener => listener(key, value))
                callback(value)
            }
            ch?.addEventListener("message", onMessage as EventListener)
            return () => {
                unsubscribeStorage?.()
                ch?.removeEventListener("message", onMessage as EventListener)
            }
        },
    }
}

/** jotai's JSON localStorage with the rules above. */
export function playerSettingsStorage<V>(normalize?: (value: unknown) => V | null) {
    return withProfileTabs<V, ReturnType<typeof createJSONStorage<V>>>(createJSONStorage<V>(() => localStorage), normalize)
}
