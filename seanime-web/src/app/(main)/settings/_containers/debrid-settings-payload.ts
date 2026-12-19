import { Models_DebridSettings } from "@/api/generated/types"

/**
 * Values of the debrid settings form. The API key field starts empty: the server never sends the
 * stored key back (#277), only whether one is configured.
 */
export type DebridSettingsFormValues = {
    enabled: boolean
    provider: string
    apiKey?: string
    clearApiKey?: boolean
    includeDebridStreamInLibrary: boolean
    streamAutoSelect: boolean
    streamPreferredResolution: string
}

/**
 * Builds the settings to save. An empty key keeps the key stored on the server, a new key replaces
 * it, and clearApiKey removes it.
 */
export function buildDebridSettingsPayload(settings: Models_DebridSettings, data: DebridSettingsFormValues): Models_DebridSettings {
    const apiKey = data.provider === "dummy" ? "" : (data.apiKey ?? "").trim()
    const clearApiKey = !apiKey && !!data.clearApiKey
    return {
        ...settings,
        enabled: data.enabled,
        provider: data.provider === "-" ? "" : data.provider,
        apiKey,
        clearApiKey,
        includeDebridStreamInLibrary: data.includeDebridStreamInLibrary,
        streamAutoSelect: data.streamAutoSelect,
        streamPreferredResolution: data.streamPreferredResolution === "-" ? "" : data.streamPreferredResolution,
    }
}
