import { describe, expect, it, vi } from "vitest"
import { createTabClientIdentity, KeyValueStorage, TabLocks } from "./client-id"

function memoryStorage(initial: Record<string, string> = {}): KeyValueStorage & { data: Record<string, string> } {
    const data = { ...initial }
    return {
        data,
        getItem: key => key in data ? data[key] : null,
        setItem: (key, value) => void (data[key] = value),
        removeItem: key => void delete data[key],
    }
}

/**
 * One browser: Web Locks shared by its tabs, each held by the page that took it until that page
 * goes away (a reload or a closed tab releases its locks).
 */
function fakeBrowser() {
    const held = new Map<string, number>() // lock name -> page (navigator.locks.query() shows them)
    let nextPage = 1
    // The server: makes a tab id (as the X-Seanime-Client-Tab rule does) and counts the calls.
    let minted = 0

    function openPage(storage: KeyValueStorage & { data: Record<string, string> }) {
        const page = nextPage++
        const locks: TabLocks = {
            claim: async (name) => {
                if (held.has(name)) return null
                held.set(name, page)
                return () => {
                    if (held.get(name) === page) held.delete(name)
                }
            },
        }
        const identity = createTabClientIdentity({ storage, locks })
        const mint = vi.fn(async () => {
            minted++
            identity.set(`browser~tab${minted}`, `proof${minted}`)
        })
        const close = () => {
            for (const [name, owner] of held) if (owner === page) held.delete(name)
        }
        return { identity, storage, mint, close }
    }

    return {
        /** A new tab: empty sessionStorage. */
        newTab: () => openPage(memoryStorage()),
        /** The same tab reloaded: the old page goes away, its sessionStorage stays. */
        reload: (tab: ReturnType<typeof openPage>) => {
            tab.close()
            return openPage(tab.storage)
        },
        /** "Duplicate tab": a new tab with a copy of the original's sessionStorage. */
        duplicate: (tab: ReturnType<typeof openPage>) => openPage(memoryStorage(tab.storage.data)),
        /** The lock names any page of the site can list (navigator.locks.query()). */
        lockNames: () => [...held.keys()],
        /** A tab of an earlier version: its sessionStorage has no lock token, it locks the id. */
        oldVersionTab: (clientId: string) => {
            held.set("garceslab-tab-client:" + clientId, nextPage++)
            return memoryStorage({ "garceslab-tab-client-id": clientId, "garceslab-tab-client-id-proof": "old-proof" })
        },
        openPage,
    }
}

describe("the client id of a tab (#397)", () => {
    it("a new tab asks the server for its own id, once, however many requests wait for it", async () => {
        const browser = fakeBrowser()
        const tab = browser.newTab()
        expect(tab.identity.get().clientId).toBe("")

        await Promise.all([tab.identity.ensure(tab.mint), tab.identity.ensure(tab.mint), tab.identity.ensure(tab.mint)])
        expect(tab.mint).toHaveBeenCalledTimes(1)
        expect(tab.identity.get()).toEqual({ clientId: "browser~tab1", clientIdProof: "proof1" })

        const other = browser.newTab()
        await other.identity.ensure(other.mint)
        expect(other.identity.get().clientId).toBe("browser~tab2")
    })

    it("a reload keeps the tab's id without asking again", async () => {
        const browser = fakeBrowser()
        const tab = browser.newTab()
        await tab.identity.ensure(tab.mint)

        const reloaded = browser.reload(tab)
        await reloaded.identity.ensure(reloaded.mint)
        expect(reloaded.mint).not.toHaveBeenCalled()
        expect(reloaded.identity.get()).toEqual({ clientId: "browser~tab1", clientIdProof: "proof1" })
    })

    it("a duplicated tab gets a new id and the original keeps its own", async () => {
        const browser = fakeBrowser()
        const original = browser.newTab()
        await original.identity.ensure(original.mint)

        const copy = browser.duplicate(original)
        expect(copy.identity.get().clientId).toBe("browser~tab1") // the copied sessionStorage
        const seen: string[] = []
        copy.identity.subscribe(i => seen.push(i.clientId))
        await copy.identity.ensure(copy.mint)
        expect(copy.mint).toHaveBeenCalledTimes(1)
        expect(copy.identity.get().clientId).toBe("browser~tab2")
        expect(copy.storage.data["garceslab-tab-client-id"]).toBe("browser~tab2")
        expect(seen).toContain("browser~tab2")

        // Reloading either keeps each one's id.
        const originalReloaded = browser.reload(original)
        await originalReloaded.identity.ensure(originalReloaded.mint)
        expect(originalReloaded.identity.get().clientId).toBe("browser~tab1")
        const copyReloaded = browser.reload(copy)
        await copyReloaded.identity.ensure(copyReloaded.mint)
        expect(copyReloaded.identity.get().clientId).toBe("browser~tab2")
    })

    it("the lock names other pages can list never show a tab's id", async () => {
        const browser = fakeBrowser()
        const a = browser.newTab()
        await a.identity.ensure(a.mint)
        const b = browser.newTab()
        await b.identity.ensure(b.mint)
        a.identity.set("browser~tab7", "proof7") // a new id from the server: a new lock
        await Promise.resolve()
        const names = browser.lockNames()
        expect(names.length).toBe(2)
        for (const name of names) {
            for (const id of ["browser~tab1", "browser~tab2", "browser~tab7", "tab1", "tab2", "tab7"]) {
                expect(name).not.toContain(id)
            }
        }
    })

    it("an earlier version's open tab is still told apart from its duplicate", async () => {
        const browser = fakeBrowser()
        const copied = browser.oldVersionTab("browser~old") // the open tab locks its id
        const copy = browser.openPage(memoryStorage(copied.data))
        await copy.identity.ensure(copy.mint)
        expect(copy.mint).toHaveBeenCalledTimes(1)
        expect(copy.identity.get().clientId).toBe("browser~tab1")
    })

    it("an earlier version's id is kept when no tab of it is open, and leaves the lock names", async () => {
        const browser = fakeBrowser()
        const storage = memoryStorage({ "garceslab-tab-client-id": "browser~old", "garceslab-tab-client-id-proof": "p" })
        const tab = browser.openPage(storage)
        await tab.identity.ensure(tab.mint)
        expect(tab.mint).not.toHaveBeenCalled()
        expect(tab.identity.get().clientId).toBe("browser~old")
        expect(browser.lockNames().some(n => n.includes("browser~old"))).toBe(false)
    })

    it("a tab that closed leaves its id to the tab that reopens with its storage", async () => {
        const browser = fakeBrowser()
        const tab = browser.newTab()
        await tab.identity.ensure(tab.mint)
        tab.close()
        const restored = browser.duplicate(tab) // e.g. "reopen closed tab" restores sessionStorage
        await restored.identity.ensure(restored.mint)
        expect(restored.mint).not.toHaveBeenCalled()
        expect(restored.identity.get().clientId).toBe("browser~tab1")
    })

    it("asks again on the next request when the server couldn't be reached", async () => {
        const tab = fakeBrowser().newTab()
        const failing = vi.fn(async () => {
            throw new Error("offline")
        })
        await tab.identity.ensure(failing)
        expect(tab.identity.get().clientId).toBe("")
        await tab.identity.ensure(tab.mint)
        expect(tab.mint).toHaveBeenCalledTimes(1)
        expect(tab.identity.get().clientId).toBe("browser~tab1")
    })

    it("takes a renewed proof, and a new id from the server, and keeps them for the reload", async () => {
        const browser = fakeBrowser()
        const tab = browser.newTab()
        await tab.identity.ensure(tab.mint)
        tab.identity.set("browser~tab1", "renewed")
        expect(tab.identity.get().clientIdProof).toBe("renewed")
        tab.identity.set("browser~tab9", "proof9")
        await Promise.resolve()
        const reloaded = browser.reload(tab)
        await reloaded.identity.ensure(reloaded.mint)
        expect(reloaded.identity.get()).toEqual({ clientId: "browser~tab9", clientIdProof: "proof9" })
    })

    it("drops the browser-wide id kept before", () => {
        const legacy = memoryStorage({ "seanime-client-id": "old-browser-id" })
        const storage = memoryStorage({ "seanime-client-id-proof": "old-proof" })
        const identity = createTabClientIdentity({ storage, locks: null, legacyStorage: legacy })
        expect(identity.get().clientId).toBe("")
        expect(legacy.data).toEqual({})
        expect(storage.data).toEqual({})
    })
})

describe("which builds ask for a client id per tab (#397)", () => {
    it("the web app in a browser does; the desktop and mobile apps keep their identity", async () => {
        const { isBrowserBuild } = await import("./client-id")
        expect(isBrowserBuild("", false)).toBe(true) // the server's own build names no platform
        expect(isBrowserBuild("web", false)).toBe(true)
        expect(isBrowserBuild("denshi", true)).toBe(false)
        expect(isBrowserBuild("", true)).toBe(false) // Tauri desktop
        expect(isBrowserBuild("mobile", false)).toBe(false)
    })
})
