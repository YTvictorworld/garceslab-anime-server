import { SubTranslate_GlossaryEntry, SubTranslate_Settings } from "@/api/generated/types"

/**
 * Garceslab Anime: helpers of Settings → Translation (subtitle translation on the server,
 * docs/features/subtitle-translation-implementation.md). Pure functions, tested in
 * subtranslate.test.ts.
 */

/**
 * The body of PATCH /api/v1/subtranslate/settings (Go: subtranslate.SettingsPatch). Every field is
 * optional: a missing one keeps the saved value. apiKey "" removes the saved key.
 */
export type SubTranslateSettingsPatch = {
    enabled?: boolean
    url?: string
    apiKey?: string
    models?: Record<string, string>
    defaultPreset?: string
    defaultTarget?: string
    honorifics?: string
    signs?: string
    gapFallback?: string
    maxWaitSec?: number
    sourceLanguages?: string[]
    prepareNext?: boolean
    airingQueue?: boolean
    autoSync?: boolean
    retentionDays?: number
    maxSizeMb?: number
    maxLiveJobs?: number
    slots?: number
    contextTokens?: number
    thermalCpuPause?: number
    thermalGpuPause?: number
    thermalCpuResume?: number
    thermalGpuResume?: number
    batchPauseSec?: number
    allowScan?: boolean
    nightFrom?: number
    nightTo?: number
}

export const DEFAULT_SUBTRANSLATE_URL = "http://garceslab-llm:8080/v1"

/** The quality presets; the server names them in Spanish. */
export const SUBTRANSLATE_PRESETS = [
    { value: "equilibrado", label: "Balanced" },
    { value: "calidad", label: "High quality" },
] as const

export function presetLabel(preset: string | undefined): string {
    if (preset === "rapido") return "Fast"
    return SUBTRANSLATE_PRESETS.find(p => p.value === preset)?.label ?? (preset || "Default")
}

export const SUBTRANSLATE_TARGETS = [
    { value: "es-419", label: "Latin American Spanish" },
    { value: "es-ES", label: "Spanish (Spain)" },
] as const

export function targetLabel(target: string | undefined): string {
    return SUBTRANSLATE_TARGETS.find(t => t.value === target)?.label ?? (target || "")
}

export const SUBTRANSLATE_JOB_STATUSES = [
    { value: "queued", label: "Waiting" },
    { value: "extracting", label: "Reading subtitles" },
    { value: "translating", label: "Translating" },
    { value: "done", label: "Done" },
    { value: "failed", label: "Failed" },
    { value: "cancelled", label: "Cancelled" },
] as const

export function jobStatusLabel(status: string): string {
    return SUBTRANSLATE_JOB_STATUSES.find(s => s.value === status)?.label ?? status
}

export function jobStatusIntent(status: string): "gray" | "blue" | "success" | "alert" | "warning" {
    switch (status) {
        case "done":
            return "success"
        case "failed":
            return "alert"
        case "cancelled":
            return "gray"
        case "queued":
            return "warning"
        default:
            return "blue"
    }
}

/** A job that can still be stopped. */
export function jobIsActive(status: string): boolean {
    return status === "queued" || status === "extracting" || status === "translating"
}

const AIRING_STATUS_LABELS: Record<string, string> = {
    "waiting": "Waiting",
    "searching": "Checking",
    "queued": "Translating",
    "done": "Done",
    "has-spanish": "Already has Spanish",
    "expired": "Gave up (no release after 7 days)",
    "cancelled": "Cancelled",
}

export function airingStatusLabel(status: string): string {
    return AIRING_STATUS_LABELS[status] ?? status
}

/** An airing entry that is still being watched for ("Check now" and "Cancel" apply). */
export function airingIsOpen(status: string): boolean {
    return status === "waiting" || status === "searching"
}

export const GLOSSARY_KINDS = [
    { value: "name", label: "Name" },
    { value: "term", label: "Term" },
    { value: "phrase", label: "Catchphrase" },
    { value: "idiom", label: "Expression" },
    { value: "doubt", label: "Unsure" },
] as const

/** The environment variable that fixes a setting (Settings.fromEnv uses the JSON names). */
const ENV_VARS: Record<string, string> = {
    enabled: "SEANIME_SUBTRANSLATE_ENABLED",
    url: "SEANIME_SUBTRANSLATE_URL",
    apiKey: "SEANIME_SUBTRANSLATE_API_KEY",
    retentionDays: "SEANIME_SUBTRANSLATE_RETENTION_DAYS",
    maxSizeMb: "SEANIME_SUBTRANSLATE_MAX_SIZE_GB",
    maxLiveJobs: "SEANIME_SUBTRANSLATE_MAX_LIVE_JOBS",
}

export function isFromEnv(settings: Pick<SubTranslate_Settings, "fromEnv"> | undefined, key: string): boolean {
    return !!settings?.fromEnv?.includes(key)
}

/** The note shown under a field fixed by an environment variable. */
export function fromEnvNote(key: string): string {
    const v = ENV_VARS[key]
    return v ? `Set by ${v} on the server, so it can't be changed here.` : "Set on the server, so it can't be changed here."
}

/** "en, ja , pt-BR," → ["en", "ja", "pt-BR"] (empty items and repeats dropped). */
export function parseLanguageList(text: string): string[] {
    const out: string[] = []
    for (const part of text.split(",")) {
        const v = part.trim()
        if (v && !out.includes(v)) out.push(v)
    }
    return out
}

/** The values of the settings form. */
export type SubTranslateFormValues = {
    enabled: boolean
    url: string
    apiKey: string
    clearApiKey: boolean
    modelEquilibrado: string
    modelCalidad: string
    defaultPreset: string
    defaultTarget: string
    honorifics: string
    signs: string
    gapFallback: string
    maxWaitSec: number
    sourceLanguages: string
    prepareNext: boolean
    airingQueue: boolean
    autoSync: boolean
    keepForever: boolean
    retentionDays: number
    maxSizeMb: number
    maxLiveJobs: number
    slots: number
    contextTokens: number
    thermalCpuPause: number
    thermalGpuPause: number
    thermalCpuResume: number
    thermalGpuResume: number
    batchPauseSec: number
    allowScan: boolean
    nightFrom: number
    nightTo: number
}

export function settingsToFormValues(s: SubTranslate_Settings): SubTranslateFormValues {
    return {
        enabled: s.enabled,
        url: s.url || "",
        apiKey: "",
        clearApiKey: false,
        modelEquilibrado: s.models?.["equilibrado"] ?? "",
        modelCalidad: s.models?.["calidad"] ?? "",
        defaultPreset: s.defaultPreset || "equilibrado",
        defaultTarget: s.defaultTarget || "es-419",
        honorifics: s.honorifics || "keep",
        signs: s.signs || "simple",
        gapFallback: s.gapFallback || "source",
        maxWaitSec: s.maxWaitSec || 8,
        sourceLanguages: (s.sourceLanguages ?? []).join(", "),
        prepareNext: s.prepareNext,
        airingQueue: s.airingQueue,
        autoSync: s.autoSync,
        keepForever: !s.retentionDays,
        retentionDays: s.retentionDays || 90,
        maxSizeMb: s.maxSizeMb || 0,
        maxLiveJobs: s.maxLiveJobs || 0,
        slots: s.slots || 0,
        contextTokens: s.contextTokens || 0,
        thermalCpuPause: s.thermalCpuPause || 0,
        thermalGpuPause: s.thermalGpuPause || 0,
        thermalCpuResume: s.thermalCpuResume || 0,
        thermalGpuResume: s.thermalGpuResume || 0,
        batchPauseSec: s.batchPauseSec || 0,
        allowScan: s.allowScan,
        nightFrom: s.nightFrom || 0,
        nightTo: s.nightTo || 0,
    }
}

/** Returns an error message for the form, or "" when it can be saved. */
export function validateFormValues(v: SubTranslateFormValues): string {
    const url = v.url.trim()
    if (url && !url.startsWith("http://") && !url.startsWith("https://")) return "The server URL must start with http:// or https://"
    if (v.maxWaitSec < 5 || v.maxWaitSec > 10) return "The wait before playing must be between 5 and 10 seconds."
    if (!v.keepForever && v.retentionDays < 90) return "Keep translations for at least 90 days, or choose to keep them forever."
    if (v.maxSizeMb < 0) return "The size limit can't be negative."
    if (v.nightFrom < 0 || v.nightFrom > 23 || v.nightTo < 0 || v.nightTo > 23) return "Night hours go from 0 to 23."
    return ""
}

/**
 * Builds the PATCH body: only what changed, never a field fixed by an environment variable. The API
 * key is sent only when a new one was typed ("" when "Remove" was chosen); empty keeps it.
 */
export function buildSettingsPatch(s: SubTranslate_Settings, v: SubTranslateFormValues): SubTranslateSettingsPatch {
    const patch: SubTranslateSettingsPatch = {}
    const env = (k: string) => isFromEnv(s, k)
    const set = <K extends keyof SubTranslateSettingsPatch>(k: K, next: SubTranslateSettingsPatch[K], prev: unknown) => {
        if (env(k)) return
        if (JSON.stringify(next) !== JSON.stringify(prev)) patch[k] = next
    }

    set("enabled", v.enabled, s.enabled)
    set("url", v.url.trim(), s.url || "")
    if (!env("apiKey")) {
        const key = v.apiKey.trim()
        if (key) patch.apiKey = key
        else if (v.clearApiKey && s.apiKeyConfigured) patch.apiKey = ""
    }

    const models: Record<string, string> = { ...(s.models ?? {}) }
    const putModel = (preset: string, name: string) => {
        const n = name.trim()
        if (n) models[preset] = n
        else delete models[preset]
    }
    putModel("equilibrado", v.modelEquilibrado)
    putModel("calidad", v.modelCalidad)
    set("models", models, s.models ?? {})

    set("defaultPreset", v.defaultPreset, s.defaultPreset)
    set("defaultTarget", v.defaultTarget, s.defaultTarget)
    set("honorifics", v.honorifics, s.honorifics)
    set("signs", v.signs, s.signs)
    set("gapFallback", v.gapFallback, s.gapFallback)
    set("maxWaitSec", v.maxWaitSec, s.maxWaitSec)
    set("sourceLanguages", parseLanguageList(v.sourceLanguages), s.sourceLanguages ?? [])
    set("prepareNext", v.prepareNext, s.prepareNext)
    set("airingQueue", v.airingQueue, s.airingQueue)
    set("autoSync", v.autoSync, s.autoSync)
    set("retentionDays", v.keepForever ? 0 : v.retentionDays, s.retentionDays || 0)
    set("maxSizeMb", v.maxSizeMb, s.maxSizeMb || 0)
    set("maxLiveJobs", v.maxLiveJobs, s.maxLiveJobs || 0)
    set("slots", v.slots, s.slots || 0)
    set("contextTokens", v.contextTokens, s.contextTokens || 0)
    set("thermalCpuPause", v.thermalCpuPause, s.thermalCpuPause || 0)
    set("thermalGpuPause", v.thermalGpuPause, s.thermalGpuPause || 0)
    set("thermalCpuResume", v.thermalCpuResume, s.thermalCpuResume || 0)
    set("thermalGpuResume", v.thermalGpuResume, s.thermalGpuResume || 0)
    set("batchPauseSec", v.batchPauseSec, s.batchPauseSec || 0)
    set("allowScan", v.allowScan, s.allowScan)
    set("nightFrom", v.nightFrom, s.nightFrom || 0)
    set("nightTo", v.nightTo, s.nightTo || 0)
    return patch
}

/** A new, empty glossary row for an anime (0: the global glossary). */
export function newGlossaryEntry(mediaId: number): SubTranslate_GlossaryEntry {
    return { mediaId, source: "", target: "", kind: "name", origin: "user", locked: true, review: false }
}

/** The rows to save: trimmed, without empty sources, the last one of a repeated source wins. */
export function cleanGlossary(mediaId: number, entries: SubTranslate_GlossaryEntry[]): SubTranslate_GlossaryEntry[] {
    const bySource = new Map<string, SubTranslate_GlossaryEntry>()
    for (const e of entries) {
        const source = e.source.trim()
        if (!source) continue
        bySource.set(source.toLowerCase(), { ...e, mediaId, source, target: e.target.trim() })
    }
    return [...bySource.values()]
}

/** Unix seconds → local date and time ("" for 0). */
export function formatUnix(sec: number | undefined): string {
    if (!sec) return ""
    return new Date(sec * 1000).toLocaleString()
}

export function formatMB(mb: number | undefined): string {
    const v = mb ?? 0
    return v >= 1024 ? `${(v / 1024).toFixed(1)} GB` : `${v.toFixed(v < 10 ? 1 : 0)} MB`
}
