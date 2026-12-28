import { describe, expect, it } from "vitest"
import {
    appTimeZone,
    AUTOMATIC_TIME_ZONE,
    BUILT_IN_TIME_ZONES,
    dayKey,
    formatAiringTime,
    formatClock,
    formatUtcOffset,
    formatWeekday,
    isValidTimeZone,
    resolveTimeZone,
    SUGGESTED_TIME_ZONES,
    timeZoneCity,
    timeZoneGroups,
    timeZoneOffsetLabel,
    timeZoneOffsetMinutes,
    timeZoneSettingLabel,
} from "./time-zone"

const SANTO_DOMINGO = "America/Santo_Domingo"
const ADAK = "America/Adak"
const NEW_YORK = "America/New_York"
// Tuesday 2026-12-01 12:00 UTC: 08:00 in Santo Domingo, 02:00 in Adak.
const NOW = Date.parse("2026-12-01T12:00:00Z")
// Wednesday 2026-12-02 05:00 UTC: 01:00 Wednesday in Santo Domingo, 19:00 Tuesday in Adak.
const EPISODE = Date.parse("2026-12-02T05:00:00Z")

describe("time zone setting", () => {
    it("uses the profile's setting, else the browser's zone", () => {
        expect(resolveTimeZone({ setting: SANTO_DOMINGO, device: ADAK })).toEqual({
            zone: SANTO_DOMINGO, source: "setting", name: SANTO_DOMINGO, ignoredSetting: null,
        })
        // Automatic: the formatters get no zone, i.e. the browser's.
        expect(resolveTimeZone({ setting: AUTOMATIC_TIME_ZONE, device: ADAK })).toEqual({
            zone: undefined, source: "device", name: ADAK, ignoredSetting: null,
        })
        expect(appTimeZone(SANTO_DOMINGO)).toBe(SANTO_DOMINGO)
        expect(appTimeZone("")).toBeUndefined()
        expect(appTimeZone(null)).toBeUndefined()
    })

    it("a stored zone the browser doesn't know falls back safely", () => {
        for (const bad of ["Mars/Olympus_Mons", "America/Santo Domingo", "not a zone", 42, null, undefined, "x".repeat(65)]) {
            expect(isValidTimeZone(bad), String(bad)).toBe(false)
        }
        const resolved = resolveTimeZone({ setting: "Mars/Olympus_Mons", device: ADAK })
        expect(resolved.zone).toBeUndefined()
        expect(resolved.source).toBe("device")
        expect(resolved.ignoredSetting).toBe("Mars/Olympus_Mons")
        // The formatters never throw on it either: they use the browser's zone.
        expect(() => formatAiringTime(EPISODE / 1000, "Mars/Olympus_Mons")).not.toThrow()
        expect(formatAiringTime(EPISODE / 1000, "Mars/Olympus_Mons")).toBe(formatAiringTime(EPISODE / 1000))
        expect(dayKey(EPISODE, "Mars/Olympus_Mons")).toBe(dayKey(EPISODE))
    })

    it("Settings shows which zone Automatic uses", () => {
        expect(timeZoneSettingLabel(resolveTimeZone({ setting: "", device: ADAK }), NOW)).toBe("Automatic (America/Adak, UTC-10)")
        expect(timeZoneSettingLabel(resolveTimeZone({ setting: SANTO_DOMINGO, device: ADAK }), NOW)).toBe("America/Santo_Domingo (UTC-4)")
        expect(timeZoneSettingLabel(resolveTimeZone({ setting: "", device: null }), NOW)).toMatch(/^Automatic \(UTC/)
    })
})

describe("formatting in the chosen zone", () => {
    it("the same instant in Santo Domingo and in Adak", () => {
        expect(formatAiringTime(EPISODE / 1000, SANTO_DOMINGO)).toBe("Wed, Dec 2, 1:00 AM")
        expect(formatAiringTime(EPISODE / 1000, ADAK)).toBe("Tue, Dec 1, 7:00 PM")
        expect(formatClock(EPISODE, SANTO_DOMINGO)).toBe("01:00")
        expect(formatClock(EPISODE, ADAK)).toBe("19:00")
        expect(formatClock(EPISODE, SANTO_DOMINGO, { hour12: true })).toBe("1:00 AM")
        expect(formatClock(EPISODE, ADAK, { hour12: true })).toBe("7:00 PM")
        expect(formatWeekday(EPISODE, SANTO_DOMINGO)).toBe("Wednesday")
        expect(formatWeekday(EPISODE, ADAK)).toBe("Tuesday")
    })

    it("schedule day boundary: 05:00 UTC is Wednesday in Santo Domingo and Tuesday in Adak", () => {
        expect(dayKey(EPISODE, SANTO_DOMINGO)).toBe("2026-12-02")
        expect(dayKey(EPISODE, ADAK)).toBe("2026-12-01")
        expect(dayKey(EPISODE, "UTC")).toBe("2026-12-02")
    })

    it("midnight is 00:00, not 24:00", () => {
        expect(formatClock(Date.parse("2026-12-02T04:00:00Z"), SANTO_DOMINGO)).toBe("00:00")
    })
})

describe("offsets", () => {
    it("also across daylight saving and for half hours", () => {
        expect(timeZoneOffsetMinutes(SANTO_DOMINGO, NOW)).toBe(-240)
        expect(timeZoneOffsetLabel(SANTO_DOMINGO, NOW)).toBe("UTC-4")
        expect(timeZoneOffsetLabel(SANTO_DOMINGO, Date.parse("2026-07-01T12:00:00Z"))).toBe("UTC-4")
        expect(timeZoneOffsetLabel(ADAK, NOW)).toBe("UTC-10")
        expect(timeZoneOffsetLabel(ADAK, Date.parse("2026-07-01T12:00:00Z"))).toBe("UTC-9")
        expect(timeZoneOffsetLabel(NEW_YORK, NOW)).toBe("UTC-5")
        expect(timeZoneOffsetLabel("Asia/Kolkata", NOW)).toBe("UTC+5:30")
        expect(timeZoneOffsetLabel("UTC", NOW)).toBe("UTC")
        expect(timeZoneOffsetMinutes(SANTO_DOMINGO, Date.parse("2026-12-02T04:00:00Z"))).toBe(-240)
        expect(formatUtcOffset(-570)).toBe("UTC-9:30")
    })
})

describe("the list of zones", () => {
    it("suggested zones first with the Caribbean on top, then regions by offset", () => {
        const groups = timeZoneGroups({ now: NOW, available: [...BUILT_IN_TIME_ZONES] })
        expect(groups[0].title).toBe("Suggested")
        expect(groups[0].zones[0]).toMatchObject({ id: SANTO_DOMINGO, city: "Santo Domingo", offsetLabel: "UTC-4" })
        expect(groups[0].zones.map(zone => zone.id)).toEqual([...SUGGESTED_TIME_ZONES])
        expect(groups.map(group => group.title))
            .toEqual(["Suggested", "Americas", "Atlantic", "Europe", "Africa", "Asia", "Australia & Pacific", "Other"])
        const americas = groups.find(group => group.title === "Americas")!
        for (let i = 1; i < americas.zones.length; i++) {
            expect(americas.zones[i - 1].offsetMinutes).toBeLessThanOrEqual(americas.zones[i].offsetMinutes)
        }
        const listed = groups.slice(1).flatMap(group => group.zones.map(zone => zone.id))
        expect(new Set(listed).size).toBe(listed.length)
        expect(listed.length).toBe(BUILT_IN_TIME_ZONES.length)
        expect(timeZoneCity("America/Argentina/Buenos_Aires")).toBe("Buenos Aires")
    })

    it("skips unknown and legacy names, and keeps the current choice visible", () => {
        const groups = timeZoneGroups({
            now: NOW,
            available: ["Europe/Madrid", "Mars/Olympus_Mons", "EST", "Etc/GMT+4", "Indian/Maldives", "Europe/Madrid"],
            current: "Pacific/Kiritimati",
        })
        expect(groups[0].zones[0]).toMatchObject({ id: "Pacific/Kiritimati", offsetLabel: "UTC+14" })
        expect(groups.slice(1).map(group => [group.title, group.zones.map(zone => zone.id)])).toEqual([
            ["Europe", ["Europe/Madrid"]],
            ["Indian Ocean", ["Indian/Maldives"]],
        ])
        expect(timeZoneGroups({ now: NOW, available: [], current: "Mars/Olympus_Mons" })[0].zones[0].id).toBe(SANTO_DOMINGO)
    })
})
