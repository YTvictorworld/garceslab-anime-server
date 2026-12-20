import { describe, expect, it } from "vitest"
import {
    EMPTY_SETTINGS_SECRETS_FORM_VALUES,
    mediaPlayerSecretsPayload,
    nakamaSecretsPayload,
    secretSettingPayload,
    torrentSecretsPayload,
} from "./settings-secrets"

describe("secretSettingPayload", () => {
    it("sends an empty value so the server keeps the stored one", () => {
        expect(secretSettingPayload("", false)).toEqual({ value: "", clear: false })
        expect(secretSettingPayload(undefined, undefined)).toEqual({ value: "", clear: false })
    })

    it("sends a new value to replace the stored one", () => {
        expect(secretSettingPayload("new password", false)).toEqual({ value: "new password", clear: false })
    })

    it("asks the server to remove it", () => {
        expect(secretSettingPayload("", true)).toEqual({ value: "", clear: true })
    })

    it("a typed value wins over remove", () => {
        expect(secretSettingPayload("new", true)).toEqual({ value: "new", clear: false })
    })
})

describe("settings secrets payloads", () => {
    it("the empty form keeps every stored secret", () => {
        const all = {
            ...mediaPlayerSecretsPayload(EMPTY_SETTINGS_SECRETS_FORM_VALUES),
            ...torrentSecretsPayload(EMPTY_SETTINGS_SECRETS_FORM_VALUES),
            ...nakamaSecretsPayload(EMPTY_SETTINGS_SECRETS_FORM_VALUES),
        }
        for (const [k, v] of Object.entries(all)) {
            expect(v, k).toBe(k.startsWith("clear") || k.endsWith("Configured") ? false : "")
        }
    })

    it("maps each form field to its settings field", () => {
        expect(mediaPlayerSecretsPayload({ vlcPassword: "a", vcTranslateApiKey: " key ", clearVcTranslateApiKey: true }, { vlcPasswordConfigured: true })).toEqual({
            vlcPassword: "a", vlcPasswordConfigured: true, clearVlcPassword: false,
            vcTranslateApiKey: "key", vcTranslateApiKeyConfigured: false, clearVcTranslateApiKey: false,
        })
        expect(torrentSecretsPayload({ clearQbittorrentPassword: true, transmissionPassword: "t" })).toEqual({
            qbittorrentPassword: "", qbittorrentPasswordConfigured: false, clearQbittorrentPassword: true,
            transmissionPassword: "t", transmissionPasswordConfigured: false, clearTransmissionPassword: false,
        })
        expect(nakamaSecretsPayload({ nakamaHostPassword: "h", clearNakamaRemoteServerPassword: true }, { remoteServerPasswordConfigured: true })).toEqual({
            hostPassword: "h", hostPasswordConfigured: false, clearHostPassword: false,
            remoteServerPassword: "", remoteServerPasswordConfigured: true, clearRemoteServerPassword: true,
        })
    })
})
