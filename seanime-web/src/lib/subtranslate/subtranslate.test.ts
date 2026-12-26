import { SubTranslate_Settings } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import {
    airingIsOpen,
    buildSettingsPatch,
    cleanGlossary,
    fromEnvNote,
    jobIsActive,
    parseLanguageList,
    presetLabel,
    settingsToFormValues,
    validateFormValues,
} from "./subtranslate"

function settings(over: Partial<SubTranslate_Settings> = {}): SubTranslate_Settings {
    return {
        enabled: true,
        url: "http://garceslab-llm:8080/v1",
        apiKeyConfigured: true,
        models: { equilibrado: "qwen-14b" },
        defaultPreset: "equilibrado",
        defaultTarget: "es-419",
        honorifics: "keep",
        signs: "simple",
        gapFallback: "source",
        maxWaitSec: 8,
        sourceLanguages: ["en", "pt-BR"],
        prepareNext: true,
        airingQueue: true,
        autoSync: true,
        retentionDays: 0,
        maxSizeMb: 0,
        maxLiveJobs: 3,
        slots: 2,
        allowScan: false,
        nightFrom: 0,
        nightTo: 0,
        ...over,
    }
}

describe("subtitle translation settings", () => {
    it("sends nothing when nothing changed, and keeps the saved API key", () => {
        const s = settings()
        expect(buildSettingsPatch(s, settingsToFormValues(s))).toEqual({})
    })

    it("sends only what changed", () => {
        const s = settings()
        const v = { ...settingsToFormValues(s), defaultTarget: "es-ES", sourceLanguages: " en, ja ,en,", modelCalidad: "big" }
        expect(buildSettingsPatch(s, v)).toEqual({
            defaultTarget: "es-ES",
            sourceLanguages: ["en", "ja"],
            models: { equilibrado: "qwen-14b", calidad: "big" },
        })
    })

    it("replaces the API key when one is typed and removes it with an empty string", () => {
        const s = settings()
        expect(buildSettingsPatch(s, { ...settingsToFormValues(s), apiKey: " sk-1 " })).toEqual({ apiKey: "sk-1" })
        expect(buildSettingsPatch(s, { ...settingsToFormValues(s), clearApiKey: true })).toEqual({ apiKey: "" })
        // Nothing to remove when no key is saved.
        const none = settings({ apiKeyConfigured: false })
        expect(buildSettingsPatch(none, { ...settingsToFormValues(none), clearApiKey: true })).toEqual({})
    })

    it("never sends a field fixed by an environment variable", () => {
        const s = settings({ fromEnv: ["url", "apiKey", "retentionDays"] })
        const v = { ...settingsToFormValues(s), url: "http://other/v1", apiKey: "x", keepForever: false, retentionDays: 120, signs: "all" }
        expect(buildSettingsPatch(s, v)).toEqual({ signs: "all" })
        expect(fromEnvNote("url")).toContain("SEANIME_SUBTRANSLATE_URL")
    })

    it("keeps translations forever by default and needs at least 90 days otherwise", () => {
        const s = settings()
        const v = settingsToFormValues(s)
        expect(v.keepForever).toBe(true)
        expect(validateFormValues(v)).toBe("")
        expect(validateFormValues({ ...v, keepForever: false, retentionDays: 30 })).not.toBe("")
        expect(buildSettingsPatch(s, { ...v, keepForever: false, retentionDays: 90 })).toEqual({ retentionDays: 90 })
        expect(buildSettingsPatch(settings({ retentionDays: 120 }), { ...v, keepForever: true })).toEqual({ retentionDays: 0 })
    })

    it("checks the wait before playing and the URL", () => {
        const v = settingsToFormValues(settings())
        expect(validateFormValues({ ...v, maxWaitSec: 4 })).not.toBe("")
        expect(validateFormValues({ ...v, maxWaitSec: 11 })).not.toBe("")
        expect(validateFormValues({ ...v, url: "garceslab-llm:8080" })).not.toBe("")
    })

    it("removes a model when its field is emptied", () => {
        const s = settings()
        expect(buildSettingsPatch(s, { ...settingsToFormValues(s), modelEquilibrado: " " })).toEqual({ models: {} })
    })
})

describe("subtitle translation helpers", () => {
    it("parses language lists", () => {
        expect(parseLanguageList("")).toEqual([])
        expect(parseLanguageList("en , ja,,pt-BR, en")).toEqual(["en", "ja", "pt-BR"])
    })

    it("cleans the glossary before saving", () => {
        const out = cleanGlossary(5, [
            { mediaId: 0, source: " Naruto ", target: " Naruto ", kind: "name", origin: "user", locked: true, review: false },
            { mediaId: 5, source: "", target: "x", kind: "term", origin: "user", locked: true, review: false },
            { mediaId: 5, source: "naruto", target: "Naruto Uzumaki", kind: "name", origin: "user", locked: true, review: false },
        ])
        expect(out).toEqual([{ mediaId: 5, source: "naruto", target: "Naruto Uzumaki", kind: "name", origin: "user", locked: true, review: false }])
    })

    it("names presets and states in plain words", () => {
        expect(presetLabel("equilibrado")).toBe("Balanced")
        expect(presetLabel("calidad")).toBe("High quality")
        expect(jobIsActive("translating")).toBe(true)
        expect(jobIsActive("done")).toBe(false)
        expect(airingIsOpen("waiting")).toBe(true)
        expect(airingIsOpen("cancelled")).toBe(false)
    })
})

describe("gap display setting", () => {
    it("is a server setting sent only when changed", () => {
        const s = { enabled: true, url: "http://garceslab-llm:8080/v1", apiKeyConfigured: false, models: {}, defaultPreset: "equilibrado",
            defaultTarget: "es-419", honorifics: "keep", signs: "simple", gapFallback: "source", maxWaitSec: 10, sourceLanguages: ["en"],
            prepareNext: true, airingQueue: true, autoSync: false, retentionDays: 0, maxSizeMb: 0, maxLiveJobs: 3, slots: 2,
            allowScan: false, nightFrom: 0, nightTo: 0 } as any
        const v = { ...settingsToFormValues(s), gapFallback: "none" }
        expect(buildSettingsPatch(s, v)).toEqual({ gapFallback: "none" })
    })
})
