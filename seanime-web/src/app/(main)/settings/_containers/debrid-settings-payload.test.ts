import { Models_DebridSettings } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { buildDebridSettingsPayload, DebridSettingsFormValues } from "./debrid-settings-payload"

const stored: Models_DebridSettings = {
    id: 1,
    enabled: true,
    provider: "torbox",
    apiKeyConfigured: true,
    includeDebridStreamInLibrary: false,
    streamAutoSelect: false,
    streamPreferredResolution: "",
}

const form: DebridSettingsFormValues = {
    enabled: true,
    provider: "torbox",
    apiKey: "",
    clearApiKey: false,
    includeDebridStreamInLibrary: true,
    streamAutoSelect: false,
    streamPreferredResolution: "-",
}

describe("buildDebridSettingsPayload", () => {
    it("sends an empty key so the server keeps the stored one", () => {
        const payload = buildDebridSettingsPayload(stored, form)
        expect(payload.apiKey).toBe("")
        expect(payload.clearApiKey).toBe(false)
        expect(payload.includeDebridStreamInLibrary).toBe(true)
        expect(payload.streamPreferredResolution).toBe("")
    })

    it("sends a new key to replace the stored one", () => {
        const payload = buildDebridSettingsPayload(stored, { ...form, apiKey: " new-key " })
        expect(payload.apiKey).toBe("new-key")
        expect(payload.clearApiKey).toBe(false)
    })

    it("asks the server to remove the key", () => {
        const payload = buildDebridSettingsPayload(stored, { ...form, clearApiKey: true })
        expect(payload.apiKey).toBe("")
        expect(payload.clearApiKey).toBe(true)
    })

    it("a typed key wins over remove", () => {
        const payload = buildDebridSettingsPayload(stored, { ...form, apiKey: "new-key", clearApiKey: true })
        expect(payload.apiKey).toBe("new-key")
        expect(payload.clearApiKey).toBe(false)
    })

    it("maps the empty choices", () => {
        const payload = buildDebridSettingsPayload(stored, { ...form, provider: "-" })
        expect(payload.provider).toBe("")
    })
})
