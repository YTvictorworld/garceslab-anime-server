// Garceslab Anime (#397): the client id of this tab.
//
// Each tab of the web app is its own device: the server sends the player's events (open the
// player, the stream's state, the translated subtitles) to one client id, and counts each client
// id as one viewer. The id used to be one for the whole browser (localStorage and the cookie), so
// starting an episode in one tab opened the player in every tab.
//
// - The tab's id and its signed proof live in sessionStorage: a reload keeps them, a new tab has
//   none and asks the server for one (the X-Seanime-Client-Tab header: the server makes the id,
//   "<browser id>~<random>", and signs it; the tab can't choose it).
// - A duplicated tab (and a link opened in a new tab, in some browsers) starts with a copy of the
//   original tab's sessionStorage. Each tab holds, for as long as it is open, a Web Lock named
//   after a random token kept with its id (never the id itself: any page of the site can list the
//   locks, and an id must not leak to another tab); a tab that can't take its stored token's lock
//   (another open tab holds it) forgets that id and gets a new one. A reload takes it back as soon
//   as the old page is gone.
// - Until the tab has its id, its requests wait for the one request that asks for it, so the tab
//   never ends up with several ids.
//
// Unit-tested in client-id.test.ts.

import { __clientPlatform__, __isDesktop__ } from "../../types/constants"

const TAB_ID_STORAGE_KEY = "garceslab-tab-client-id"
const TAB_PROOF_STORAGE_KEY = "garceslab-tab-client-id-proof"
const TAB_LOCK_STORAGE_KEY = "garceslab-tab-client-lock"
const TAB_LOCK_PREFIX = "garceslab-tab-client:"
// The browser-wide keys used before #397 (the id in localStorage).
const LEGACY_ID_STORAGE_KEY = "seanime-client-id"
const LEGACY_PROOF_STORAGE_KEY = "seanime-client-id-proof"

/** How long a tab waits for its stored id's lock before treating itself as a duplicate. */
export const DUPLICATE_TAB_WAIT_MS = 1000

/** The header with which a web tab asks the server for a client id of its own. */
export const CLIENT_TAB_HEADER = "X-Seanime-Client-Tab"

/**
 * Whether this build asks for a client id per tab: the web app in a browser (the server's own
 * build, which names no platform, or the "web" one). The desktop apps (Electron "denshi", Tauri)
 * and the mobile build keep the identity they had (no X-Seanime-Client-Tab).
 */
export const USES_TAB_IDENTITY = isBrowserBuild(__clientPlatform__, __isDesktop__)

export function isBrowserBuild(platform: string, isDesktop: boolean): boolean {
    return !isDesktop && platform !== "mobile" && platform !== "denshi"
}

export type ClientIdentity = {
    clientId: string
    clientIdProof: string
}

export type KeyValueStorage = {
    getItem(key: string): string | null
    setItem(key: string, value: string): void
    removeItem(key: string): void
}

/**
 * Exclusive locks shared by the tabs of one browser (navigator.locks). claim resolves with the
 * function that releases the lock, or null when another tab still holds it after waitMs.
 */
export type TabLocks = {
    claim(name: string, waitMs: number): Promise<(() => void) | null>
}

export type TabClientIdentityDeps = {
    /** This tab's sessionStorage (null: none, the id lives in memory only). */
    storage: KeyValueStorage | null
    /** null: the browser has no Web Locks; duplicated tabs can't be told apart then. */
    locks: TabLocks | null
    /** The browser's localStorage, only to remove the pre-#397 id. */
    legacyStorage?: KeyValueStorage | null
}

export type TabClientIdentity = ReturnType<typeof createTabClientIdentity>

function normalize(value: string | null | undefined): string {
    return (value ?? "").trim()
}

export function createTabClientIdentity(deps: TabClientIdentityDeps) {
    let clientId = ""
    let clientIdProof = ""
    // The random name of this id's Web Lock (made with the id, copied with it into a duplicate).
    let lockToken = ""
    let loaded = false
    let lockedToken = ""
    // The stored id came without a lock token: it was kept by an earlier version that named the
    // lock after the id itself, so that lock is checked once too (an open tab of that version).
    let checkIdNamedLock = false
    let releaseLock: (() => void) | null = null
    let ready: Promise<void> | null = null
    const listeners = new Set<(identity: ClientIdentity) => void>()

    const snapshot = (): ClientIdentity => ({ clientId, clientIdProof })

    function safely(fn: () => void) {
        try {
            fn()
        }
        catch {
        }
    }

    function load() {
        if (loaded) return
        loaded = true
        safely(() => {
            clientId = normalize(deps.storage?.getItem(TAB_ID_STORAGE_KEY))
            clientIdProof = normalize(deps.storage?.getItem(TAB_PROOF_STORAGE_KEY))
            lockToken = normalize(deps.storage?.getItem(TAB_LOCK_STORAGE_KEY))
        })
        if (clientId && !lockToken) {
            lockToken = newLockToken()
            checkIdNamedLock = true
            persist()
        }
        safely(() => {
            deps.legacyStorage?.removeItem(LEGACY_ID_STORAGE_KEY)
            deps.storage?.removeItem(LEGACY_PROOF_STORAGE_KEY)
        })
    }

    function persist() {
        safely(() => {
            if (clientId) deps.storage?.setItem(TAB_ID_STORAGE_KEY, clientId)
            else deps.storage?.removeItem(TAB_ID_STORAGE_KEY)
            if (clientIdProof) deps.storage?.setItem(TAB_PROOF_STORAGE_KEY, clientIdProof)
            else deps.storage?.removeItem(TAB_PROOF_STORAGE_KEY)
            if (lockToken) deps.storage?.setItem(TAB_LOCK_STORAGE_KEY, lockToken)
            else deps.storage?.removeItem(TAB_LOCK_STORAGE_KEY)
        })
    }

    function emit() {
        const s = snapshot()
        for (const l of listeners) l(s)
    }

    /** Takes the lock of the current id (waiting up to waitMs); false when another tab holds it. */
    async function lockCurrent(waitMs: number): Promise<boolean> {
        if (!deps.locks || !clientId || !lockToken || lockedToken === lockToken) return true
        const token = lockToken
        const release = await deps.locks.claim(TAB_LOCK_PREFIX + token, waitMs)
        if (!release) return false
        if (lockToken !== token) { // the id changed meanwhile: that lock is no longer this tab's
            release()
            return true
        }
        releaseLock?.()
        releaseLock = release
        lockedToken = token
        return true
    }

    /**
     * Whether the lock an earlier version named after the stored id is free (no open tab of that
     * version has this id). Checked once, then released right away: the id stays out of the lock
     * names from now on.
     */
    async function idNamedLockIsFree(): Promise<boolean> {
        if (!checkIdNamedLock || !deps.locks || !clientId) return true
        checkIdNamedLock = false
        const release = await deps.locks.claim(TAB_LOCK_PREFIX + clientId, DUPLICATE_TAB_WAIT_MS)
        if (!release) return false
        release()
        return true
    }

    /** The identity the server answered (response headers or the websocket's identity event). */
    function set(nextId: string, nextProof = ""): ClientIdentity {
        load()
        const id = normalize(nextId)
        const proof = normalize(nextProof)
        if (!id) return snapshot()
        const changed = id !== clientId || proof !== clientIdProof
        if (id !== clientId || !lockToken) lockToken = newLockToken()
        clientId = id
        clientIdProof = proof
        persist()
        if (lockedToken !== lockToken) {
            // A new id (never another tab's: the server made it for this tab) takes its new lock.
            void lockCurrent(0)
        }
        if (changed) emit()
        return snapshot()
    }

    /** The tab's identity now ("" before it has one). */
    function get(): ClientIdentity {
        load()
        return snapshot()
    }

    /**
     * Resolves once the tab has its id: keeps the stored one unless another open tab holds it (a
     * duplicated tab), and otherwise asks the server for one with mint (once for all callers).
     */
    function ensure(mint: () => Promise<void>): Promise<void> {
        if (!ready) {
            const attempt = (async () => {
                load()
                const duplicate = !!clientId && (!(await idNamedLockIsFree()) || !(await lockCurrent(DUPLICATE_TAB_WAIT_MS)))
                if (duplicate) {
                    // Another open tab has this id (this tab is its duplicate): forget it.
                    clientId = ""
                    clientIdProof = ""
                    lockToken = ""
                    persist()
                    emit()
                }
                if (!clientId) {
                    try {
                        await mint()
                    }
                    catch {
                    }
                }
                if (clientId) await lockCurrent(0)
            })()
            ready = attempt
            void attempt.then(() => {
                // No id (the server couldn't be reached): the next request asks again.
                if (!clientId && ready === attempt) ready = null
            })
        }
        return ready
    }

    function subscribe(callback: (identity: ClientIdentity) => void): () => void {
        listeners.add(callback)
        return () => void listeners.delete(callback)
    }

    return { get, set, ensure, subscribe }
}

function newLockToken(): string {
    const bytes = new Uint8Array(16)
    if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
        crypto.getRandomValues(bytes)
    } else {
        for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256)
    }
    return Array.from(bytes, b => b.toString(16).padStart(2, "0")).join("")
}

function browserStorage(kind: "sessionStorage" | "localStorage"): KeyValueStorage | null {
    if (typeof window === "undefined") return null
    try {
        return window[kind]
    }
    catch {
        return null
    }
}

function browserLocks(): TabLocks | null {
    if (typeof navigator === "undefined") return null
    const locks = (navigator as Navigator & { locks?: LockManager }).locks
    if (!locks || typeof locks.request !== "function") return null
    return {
        claim(name, waitMs) {
            return new Promise(resolve => {
                let release!: () => void
                const held = new Promise<void>(r => release = r)
                const canWait = waitMs > 0 && typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function"
                const options: LockOptions = canWait ? { signal: AbortSignal.timeout(waitMs) } : { ifAvailable: true }
                locks.request(name, options, lock => {
                    if (!lock) {
                        resolve(null)
                        return undefined
                    }
                    resolve(release)
                    return held // held until released, or until the tab closes
                }).catch(() => resolve(null))
            })
        },
    }
}

const tab = createTabClientIdentity({
    storage: browserStorage("sessionStorage"),
    locks: browserLocks(),
    legacyStorage: browserStorage("localStorage"),
})

export function setClientIdentity(clientId: string, clientIdProof = ""): ClientIdentity {
    return tab.set(clientId, clientIdProof)
}

export function getClientIdentity(): ClientIdentity {
    return tab.get()
}

export function getClientId(): string {
    return tab.get().clientId
}

export function getClientIdProof(): string {
    return tab.get().clientIdProof
}

/** Resolves once the tab has its own client id (see the top of the file). */
export function ensureTabClientIdentity(mint: () => Promise<void>): Promise<void> {
    return tab.ensure(mint)
}

export function subscribeToClientIdentity(callback: (identity: ClientIdentity) => void): () => void {
    return tab.subscribe(callback)
}

/** The identity headers of this tab's requests. */
export function clientIdentityHeaders(): Record<string, string> {
    const { clientId, clientIdProof } = tab.get()
    const headers: Record<string, string> = USES_TAB_IDENTITY ? { [CLIENT_TAB_HEADER]: "1" } : {}
    if (clientId) headers["X-Seanime-Client-Id"] = clientId
    if (clientIdProof) headers["X-Seanime-Client-Id-Proof"] = clientIdProof
    return headers
}
