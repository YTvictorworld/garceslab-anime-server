import type { Playback_ConversionStatus } from "@/api/generated/types"
import { describe, expect, it } from "vitest"
import { z } from "zod"
import { conversionFormProblem, conversionFormValues, conversionLimitHelp, conversionSchemaFields, conversionSettingsToSave, conversionStatusLines } from "./video-conversion-settings"

const status: Playback_ConversionStatus = {
    ready: true, message: "Video conversion: ready (NVIDIA GeForce RTX 3050 Laptop GPU, driver 595.71.05)", encoder: "nvenc", gpu: "NVIDIA GeForce RTX 3050 Laptop GPU",
    driver: "595.71.05", maxSimultaneousConversions: 2, running: 1, tooHot: false, cpuTemperature: 61.4, cpuTemperatureKnown: true,
    gpuTemperature: 55, gpuTemperatureKnown: true, guide: "",
}

describe("the video conversion settings", () => {
    it("shows the defaults for settings never saved, and the saved values otherwise", () => {
        expect(conversionFormValues({})).toEqual({ maxSimultaneousConversions: 2, conversionCpuPause: 85, conversionGpuPause: 82,
            conversionCpuResume: 75, conversionGpuResume: 72 })
        expect(conversionFormValues({ maxSimultaneousConversions: 0, conversionGpuPause: 80 }).maxSimultaneousConversions).toBe(0)
        expect(conversionFormValues({ conversionGpuPause: 80 }).conversionGpuPause).toBe(80)
    })

    it("keeps an untouched default unset, and saves what the admin changed (0 turns conversion off)", () => {
        const form = { ...conversionFormValues({}), maxSimultaneousConversions: 0 }
        expect(conversionSettingsToSave(form, {})).toEqual({ maxSimultaneousConversions: 0, conversionCpuPause: undefined,
            conversionGpuPause: undefined, conversionCpuResume: undefined, conversionGpuResume: undefined })
        // a value saved before stays saved, even when it equals the default now
        expect(conversionSettingsToSave(conversionFormValues({ conversionCpuPause: 85 }), { conversionCpuPause: 85 }).conversionCpuPause).toBe(85)
    })

    it("explains values the server would refuse", () => {
        expect(conversionFormProblem(conversionFormValues({}))).toBeNull()
        expect(conversionFormProblem({ ...conversionFormValues({}), maxSimultaneousConversions: 40 })).toContain("between 0 and 32")
        expect(conversionFormProblem({ ...conversionFormValues({}), conversionGpuPause: 120 })).toContain("40 and 105")
        expect(conversionFormProblem({ ...conversionFormValues({}), conversionCpuResume: 85 })).toContain("start again must be under")
        // whole numbers only (the server stores integers)
        expect(conversionFormProblem({ ...conversionFormValues({}), maxSimultaneousConversions: 1.5 })).toBe("Use a whole number of conversions, like 2.")
        expect(conversionFormProblem({ ...conversionFormValues({}), conversionGpuPause: 80.5 })).toBe("Use whole degrees for the temperatures, like 85.")
    })

    it("the form takes whole numbers only, with a plain message", () => {
        const form = z.object(conversionSchemaFields)
        expect(form.safeParse(conversionFormValues({})).success).toBe(true)
        expect(form.safeParse({ ...conversionFormValues({}), maxSimultaneousConversions: 1.5 }).error?.issues[0].message).toBe("Use a whole number, like 2.")
        expect(form.safeParse({ ...conversionFormValues({}), conversionGpuPause: 80.5 }).error?.issues[0].message).toBe("Use whole degrees, like 85.")
    })

    it("says what 0 does, then the server's guide", () => {
        expect(conversionLimitHelp({ ...status, guide: "About 2 at once." })).toBe("0 turns video conversion off. About 2 at once.")
        expect(conversionLimitHelp(undefined)).toBe("0 turns video conversion off.")
    })

    it("shows the self-check, the slots in use and the temperatures", () => {
        expect(conversionStatusLines(status)).toEqual([
            "Video conversion: ready (NVIDIA GeForce RTX 3050 Laptop GPU, driver 595.71.05)",
            "Converting now: 1 of 2.",
            "Temperatures: CPU 61 °C, GPU 55 °C.",
        ])
        expect(conversionStatusLines({ ...status, tooHot: true, cpuTemperature: 88 })[2]).toBe("Temperatures: CPU 88 °C, GPU 55 °C (too hot: no new conversion starts).")
        expect(conversionStatusLines({ ...status, maxSimultaneousConversions: 0 })[1]).toContain("Turned off")
        expect(conversionStatusLines({ ...status, cpuTemperatureKnown: false, gpuTemperatureKnown: false })).toHaveLength(2)
        expect(conversionStatusLines(undefined)).toEqual([])
    })
})
