import { describe, expect, it } from "vitest"
import { sameOriginUrl } from "./same-origin"

describe("sameOriginUrl", () => {
    const tunnel = "http://localhost:43221"

    it("keeps paths on the page's own origin (an SSH tunnel on localhost)", () => {
        expect(sameOriginUrl("/", tunnel)).toBe("http://localhost:43221/")
        expect(sameOriginUrl("/public/auth", tunnel)).toBe("http://localhost:43221/public/auth")
        expect(sameOriginUrl("/settings?tab=playback", "http://192.0.2.10:43211")).toBe("http://192.0.2.10:43211/settings?tab=playback")
    })

    it("never goes to another host, even when asked", () => {
        expect(sameOriginUrl("http://100.64.0.10:43211/", tunnel)).toBe("http://localhost:43221/")
        expect(sameOriginUrl("//100.64.0.10:43211/", tunnel)).toBe("http://localhost:43221/")
        expect(sameOriginUrl("http://localhost:43211/", tunnel)).toBe("http://localhost:43221/")
        expect(sameOriginUrl("https://localhost:43221/", tunnel)).toBe("http://localhost:43221/")
    })
})
