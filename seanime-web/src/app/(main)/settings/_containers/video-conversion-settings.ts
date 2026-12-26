// Garceslab Anime (#100, plan §4.4): the admin's video conversion settings (debrid streams in the
// browser): how many videos the server converts at once and the temperatures at which it stops and
// starts again, plus the server's self-check. Pure (video-conversion-settings.test.ts).

import type { Models_MediastreamSettings, Playback_ConversionStatus } from "@/api/generated/types"
import { z } from "zod"

/** The server's defaults (playbacksession.Default*): an unset setting means these. */
export const CONVERSION_DEFAULTS = {
    maxSimultaneousConversions: 2,
    conversionCpuPause: 85,
    conversionGpuPause: 82,
    conversionCpuResume: 75,
    conversionGpuResume: 72,
} as const

export type ConversionKey = keyof typeof CONVERSION_DEFAULTS
export type ConversionForm = Record<ConversionKey, number>

const KEYS = Object.keys(CONVERSION_DEFAULTS) as ConversionKey[]

/** The form's values: the saved ones, else the defaults. */
export function conversionFormValues(s: Partial<Models_MediastreamSettings> | null | undefined): ConversionForm {
    const out = {} as ConversionForm
    for (const k of KEYS) {
        const v = s?.[k]
        out[k] = typeof v === "number" ? v : CONVERSION_DEFAULTS[k]
    }
    return out
}

/**
 * What to save: a setting that was never set and still has its default stays unset, so a later
 * change of the server's default reaches it; anything else is saved as typed.
 */
export function conversionSettingsToSave(form: Partial<ConversionForm>, saved: Partial<Models_MediastreamSettings> | null | undefined): Partial<Record<ConversionKey, number | undefined>> {
    const out: Partial<Record<ConversionKey, number | undefined>> = {}
    for (const k of KEYS) {
        const v = form[k]
        const was = saved?.[k]
        if (typeof v !== "number" || Number.isNaN(v)) out[k] = typeof was === "number" ? was : undefined
        else if (typeof was !== "number" && v === CONVERSION_DEFAULTS[k]) out[k] = undefined
        else out[k] = v
    }
    return out
}

/** The plain-words problem with the values (null: they can be saved); the server checks the same. */
export function conversionFormProblem(f: ConversionForm): string | null {
    if (!Number.isInteger(f.maxSimultaneousConversions)) return "Use a whole number of conversions, like 2."
    for (const k of ["conversionCpuPause", "conversionGpuPause", "conversionCpuResume", "conversionGpuResume"] as const) {
        if (!Number.isInteger(f[k])) return "Use whole degrees for the temperatures, like 85."
    }
    if (f.maxSimultaneousConversions < 0 || f.maxSimultaneousConversions > 32) return "The number of simultaneous conversions must be between 0 and 32."
    for (const k of ["conversionCpuPause", "conversionGpuPause", "conversionCpuResume", "conversionGpuResume"] as const) {
        if (f[k] < 40 || f[k] > 105) return "Conversion temperatures must be between 40 and 105 °C."
    }
    if (f.conversionCpuResume >= f.conversionCpuPause || f.conversionGpuResume >= f.conversionGpuPause) {
        return "The temperature at which conversions start again must be under the one at which they stop."
    }
    return null
}

/** The status lines under the section's title. */
export function conversionStatusLines(s: Playback_ConversionStatus | null | undefined): string[] {
    if (!s) return []
    const lines = [s.message || (s.ready ? "Video conversion: ready" : "Video conversion: not available")]
    if (s.maxSimultaneousConversions === 0) lines.push("Turned off (the limit is 0): browsers play the original or a repackaged stream.")
    else lines.push(`Converting now: ${s.running} of ${s.maxSimultaneousConversions}.`)
    const temps: string[] = []
    if (s.cpuTemperatureKnown) temps.push(`CPU ${Math.round(s.cpuTemperature)} °C`)
    if (s.gpuTemperatureKnown) temps.push(`GPU ${Math.round(s.gpuTemperature)} °C`)
    if (temps.length) lines.push(`Temperatures: ${temps.join(", ")}${s.tooHot ? " (too hot: no new conversion starts)" : ""}.`)
    else if (s.tooHot) lines.push("Too hot: no new conversion starts.")
    return lines
}

/** The hint under the limit: what 0 does, then the server's guide for its card. */
export function conversionLimitHelp(s: Playback_ConversionStatus | null | undefined): string {
    return ["0 turns video conversion off.", s?.guide].filter(Boolean).join(" ")
}

const wholeDegrees = () => z.number().int("Use whole degrees, like 85.").min(40).max(105)

/** The settings form's fields for these settings: whole numbers in the server's bounds. */
export const conversionSchemaFields = {
    maxSimultaneousConversions: z.number().int("Use a whole number, like 2.").min(0).max(32),
    conversionCpuPause: wholeDegrees(),
    conversionGpuPause: wholeDegrees(),
    conversionCpuResume: wholeDegrees(),
    conversionGpuResume: wholeDegrees(),
}
