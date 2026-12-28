/**
 * Garceslab Anime: the one time zone the web app shows airing times in (the
 * Schedule, the airing schedule, "Episode N in 3 days · Wed 1:00 AM", the
 * Upcoming cards). Ported from the TV app's src/lib/time-zone.ts.
 *
 * Which zone, in order:
 * 1. the profile's **Time zone** setting (Settings → User Interface → Time
 *    zone, also in the Schedule's options), when it names a zone this browser
 *    knows. It is saved in the profile's web player preferences, so it follows
 *    the profile from one browser to another;
 * 2. the browser's own zone.
 *
 * Pure (no React), unit-tested in time-zone.test.ts. The hook that reads the
 * setting is use-app-time-zone.ts.
 */

/** The setting's value for "Automatic" (the browser's zone). */
export const AUTOMATIC_TIME_ZONE = ""

export type TimeZoneSource = "setting" | "device"

export type ResolvedTimeZone = {
    /**
     * The zone to pass to the formatters, or undefined for the browser's own
     * zone (Intl's default).
     */
    zone: string | undefined
    /** Where it comes from. */
    source: TimeZoneSource
    /** The zone's name for display, e.g. "America/Santo_Domingo"; null if the browser doesn't say. */
    name: string | null
    /** A setting that names a zone this browser doesn't know (it is ignored). */
    ignoredSetting: string | null
}

const validity = new Map<string, boolean>()

/** True for an IANA zone name this browser's Intl knows ("America/Santo_Domingo", "UTC"). */
export function isValidTimeZone(zone: unknown): zone is string {
    if (typeof zone !== "string" || zone === "" || zone.length > 64) return false
    const known = validity.get(zone)
    if (known !== undefined) return known
    let ok = false
    try {
        new Intl.DateTimeFormat("en-US", { timeZone: zone }).format(0)
        ok = true
    }
    catch {
        // RangeError: not a zone this browser knows.
    }
    validity.set(zone, ok)
    return ok
}

/** The browser's own zone, e.g. "America/New_York", or null when it doesn't say. */
export function deviceTimeZone(): string | null {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || null
    }
    catch {
        return null
    }
}

/** Setting > browser. An invalid setting is skipped, never thrown on. */
export function resolveTimeZone({
    setting,
    device = deviceTimeZone(),
}: {
    setting?: string | null
    device?: string | null
}): ResolvedTimeZone {
    const ignoredSetting = setting && !isValidTimeZone(setting) ? setting : null
    if (isValidTimeZone(setting)) return { zone: setting, source: "setting", name: setting, ignoredSetting }
    return { zone: undefined, source: "device", name: device || null, ignoredSetting }
}

/** The zone the formatters get for a setting ("" = automatic). */
export function appTimeZone(setting?: string | null): string | undefined {
    return resolveTimeZone({ setting }).zone
}

/**
 * The zone's offset from UTC at `at` (ms), in minutes (Santo Domingo: -240).
 * Computed from the zone's wall clock, which works on every browser
 * (`timeZoneName: "shortOffset"` is newer).
 */
export function timeZoneOffsetMinutes(zone: string | undefined, at: number): number {
    let parts: Intl.DateTimeFormatPart[]
    try {
        parts = new Intl.DateTimeFormat("en-US", {
            timeZone: zone,
            hourCycle: "h23",
            year: "numeric",
            month: "2-digit",
            day: "2-digit",
            hour: "2-digit",
            minute: "2-digit",
            second: "2-digit",
        }).formatToParts(new Date(at))
    }
    catch {
        return 0
    }
    const part = (type: string) => Number(parts.find(item => item.type === type)?.value ?? 0)
    const hour = part("hour") % 24
    const wall = Date.UTC(part("year"), part("month") - 1, part("day"), hour, part("minute"), part("second"))
    const whole = Math.floor(at / 1000) * 1000
    return Math.round((wall - whole) / 60000)
}

/** "UTC", "UTC-4", "UTC+5:30". */
export function formatUtcOffset(minutes: number): string {
    if (minutes === 0) return "UTC"
    const sign = minutes < 0 ? "-" : "+"
    const abs = Math.abs(minutes)
    const hours = Math.floor(abs / 60)
    const rest = abs % 60
    return `UTC${sign}${hours}${rest ? `:${String(rest).padStart(2, "0")}` : ""}`
}

/** The offset label of a zone at `at`: "UTC-10" for America/Adak in winter. */
export function timeZoneOffsetLabel(zone: string | undefined, at: number): string {
    return formatUtcOffset(timeZoneOffsetMinutes(zone, at))
}

/**
 * What Settings shows for the current choice:
 * "Automatic (America/New_York, UTC-5)" or "America/Santo_Domingo (UTC-4)".
 */
export function timeZoneSettingLabel(resolved: ResolvedTimeZone, now: number): string {
    // The offset of the zone it names (for Automatic, the browser's).
    const offsetZone = resolved.zone ?? (isValidTimeZone(resolved.name) ? resolved.name : undefined)
    const offset = timeZoneOffsetLabel(offsetZone, now)
    if (resolved.source === "setting") return `${resolved.name} (${offset})`
    const name = resolved.name ? `${resolved.name}, ` : ""
    return `Automatic (${name}${offset})`
}

///////////////////////////////////////////////////////////////////////////////
// Formatting times in the zone
///////////////////////////////////////////////////////////////////////////////

const formatters = new Map<string, Intl.DateTimeFormat>()

/** An en-US formatter in `timeZone`; an unknown zone falls back to the browser's. */
function formatter(options: Intl.DateTimeFormatOptions, timeZone?: string): Intl.DateTimeFormat {
    const zone = isValidTimeZone(timeZone) ? timeZone : undefined
    const key = `${zone ?? ""}|${JSON.stringify(options)}`
    let ret = formatters.get(key)
    if (!ret) {
        ret = new Intl.DateTimeFormat("en-US", zone ? { ...options, timeZone: zone } : options)
        formatters.set(key, ret)
    }
    return ret
}

/** The calendar day of `ms` in the zone, as "YYYY-MM-DD" (what the Schedule groups by). */
export function dayKey(ms: number, timeZone?: string): string {
    const parts = formatter({ year: "numeric", month: "2-digit", day: "2-digit" }, timeZone).formatToParts(new Date(ms))
    const part = (type: string) => parts.find(item => item.type === type)?.value ?? "00"
    return `${part("year")}-${part("month")}-${part("day")}`
}

/** "13:05" (24 h) or "1:05 PM" (12 h) in the zone. */
export function formatClock(ms: number, timeZone?: string, { hour12 = false }: { hour12?: boolean } = {}): string {
    const text = formatter(hour12
        ? { hour: "numeric", minute: "2-digit", hour12: true }
        : { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }, timeZone).format(new Date(ms))
    return text
}

/** "Wednesday" in the zone. */
export function formatWeekday(ms: number, timeZone?: string): string {
    return formatter({ weekday: "long" }, timeZone).format(new Date(ms))
}

/**
 * "Sun, Nov 30, 9:30 AM" in the zone (an IANA name), or in the browser's
 * when none is given. `airingAt` is in Unix seconds, as AniList sends it.
 */
export function formatAiringTime(airingAt: number, timeZone?: string): string {
    return formatter({
        weekday: "short",
        month: "short",
        day: "numeric",
        hour: "numeric",
        minute: "2-digit",
    }, timeZone).format(new Date(airingAt * 1000))
}

///////////////////////////////////////////////////////////////////////////////
// The list in Settings → Time zone
///////////////////////////////////////////////////////////////////////////////

/** Shown first: the Caribbean and the Americas, then a few others people pick often. */
export const SUGGESTED_TIME_ZONES = [
    "America/Santo_Domingo",
    "America/Puerto_Rico",
    "America/New_York",
    "America/Chicago",
    "America/Denver",
    "America/Los_Angeles",
    "America/Mexico_City",
    "America/Bogota",
    "America/Caracas",
    "America/Argentina/Buenos_Aires",
    "Europe/Madrid",
    "Asia/Tokyo",
    "UTC",
] as const

/**
 * The list when the browser has no `Intl.supportedValuesOf` (older browsers):
 * one or more main zones per country people are likely to live in. A zone the
 * browser doesn't know is left out.
 */
export const BUILT_IN_TIME_ZONES = [
    // Americas
    "America/Adak", "America/Anchorage", "America/Los_Angeles", "America/Tijuana", "America/Phoenix",
    "America/Denver", "America/Chicago", "America/Mexico_City", "America/Cancun", "America/Guatemala",
    "America/El_Salvador", "America/Tegucigalpa", "America/Managua", "America/Costa_Rica", "America/Panama",
    "America/New_York", "America/Toronto", "America/Havana", "America/Jamaica", "America/Port-au-Prince",
    "America/Santo_Domingo", "America/Puerto_Rico", "America/Halifax", "America/St_Johns", "America/Bogota",
    "America/Lima", "America/Guayaquil", "America/Caracas", "America/La_Paz", "America/Manaus",
    "America/Santiago", "America/Asuncion", "America/Argentina/Buenos_Aires", "America/Montevideo",
    "America/Sao_Paulo",
    // Atlantic
    "Atlantic/Azores", "Atlantic/Canary", "Atlantic/Reykjavik",
    // Europe
    "Europe/London", "Europe/Dublin", "Europe/Lisbon", "Europe/Madrid", "Europe/Paris", "Europe/Brussels",
    "Europe/Amsterdam", "Europe/Berlin", "Europe/Zurich", "Europe/Rome", "Europe/Vienna", "Europe/Stockholm",
    "Europe/Oslo", "Europe/Copenhagen", "Europe/Warsaw", "Europe/Prague", "Europe/Budapest", "Europe/Athens",
    "Europe/Bucharest", "Europe/Helsinki", "Europe/Kyiv", "Europe/Istanbul", "Europe/Moscow",
    // Africa
    "Africa/Casablanca", "Africa/Lagos", "Africa/Cairo", "Africa/Johannesburg", "Africa/Nairobi",
    // Asia
    "Asia/Jerusalem", "Asia/Riyadh", "Asia/Tehran", "Asia/Dubai", "Asia/Karachi", "Asia/Kolkata",
    "Asia/Kathmandu", "Asia/Dhaka", "Asia/Bangkok", "Asia/Ho_Chi_Minh", "Asia/Jakarta", "Asia/Manila",
    "Asia/Singapore", "Asia/Kuala_Lumpur", "Asia/Hong_Kong", "Asia/Shanghai", "Asia/Taipei", "Asia/Seoul",
    "Asia/Tokyo",
    // Australia and the Pacific
    "Australia/Perth", "Australia/Darwin", "Australia/Adelaide", "Australia/Brisbane", "Australia/Sydney",
    "Pacific/Guam", "Pacific/Auckland", "Pacific/Honolulu",
    "UTC",
] as const

const REGIONS: Record<string, string> = {
    America: "Americas",
    Atlantic: "Atlantic",
    Europe: "Europe",
    Africa: "Africa",
    Asia: "Asia",
    Indian: "Indian Ocean",
    Australia: "Australia & Pacific",
    Pacific: "Australia & Pacific",
}
const REGION_ORDER = ["Americas", "Atlantic", "Europe", "Africa", "Asia", "Indian Ocean", "Australia & Pacific", "Other"]

export type TimeZoneChoice = {
    /** The IANA name, the setting's value. */
    id: string
    /** "Santo Domingo", "Buenos Aires", "UTC". */
    city: string
    offsetMinutes: number
    /** "UTC-4". */
    offsetLabel: string
}

export type TimeZoneGroup = {
    title: string
    zones: TimeZoneChoice[]
}

/** "America/Argentina/Buenos_Aires" → "Buenos Aires". */
export function timeZoneCity(zone: string): string {
    const last = zone.split("/").pop() ?? zone
    return last.replace(/_/g, " ")
}

function regionOf(zone: string): string | null {
    if (zone === "UTC") return "Other"
    const prefix = zone.split("/")[0]
    if (!zone.includes("/")) return null
    return REGIONS[prefix] ?? null
}

/** The platform's list of zones, when it has one (Chromium 99+). */
export function platformTimeZones(): string[] | null {
    const supportedValuesOf = (Intl as unknown as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf
    if (typeof supportedValuesOf !== "function") return null
    try {
        const list = supportedValuesOf("timeZone")
        return Array.isArray(list) && list.length > 0 ? list : null
    } catch {
        return null
    }
}

/**
 * The groups of Settings → Time zone: "Suggested" first (plus the current
 * choice, if it isn't in the list), then each region sorted by offset and city.
 * `available` is the platform's list, else the built-in one. Zones the browser
 * doesn't know, and legacy names without a region ("Etc/GMT+4", "EST"), are left out.
 */
export function timeZoneGroups({
    now,
    available = platformTimeZones() ?? [...BUILT_IN_TIME_ZONES],
    current,
}: {
    now: number
    available?: readonly string[]
    current?: string | null
}): TimeZoneGroup[] {
    const choice = (id: string): TimeZoneChoice => {
        const offsetMinutes = timeZoneOffsetMinutes(id, now)
        return { id, city: timeZoneCity(id), offsetMinutes, offsetLabel: formatUtcOffset(offsetMinutes) }
    }
    const byOffset = (a: TimeZoneChoice, b: TimeZoneChoice) => a.offsetMinutes - b.offsetMinutes || a.city.localeCompare(b.city)

    const suggestedIds: string[] = SUGGESTED_TIME_ZONES.filter(isValidTimeZone)
    if (isValidTimeZone(current) && !suggestedIds.includes(current)) suggestedIds.unshift(current)
    const groups: TimeZoneGroup[] = [{ title: "Suggested", zones: suggestedIds.map(choice) }]

    const regions = new Map<string, TimeZoneChoice[]>()
    const seen = new Set<string>()
    for (const id of available) {
        if (seen.has(id)) continue
        seen.add(id)
        const region = regionOf(id)
        if (!region || !isValidTimeZone(id)) continue
        const list = regions.get(region) ?? []
        list.push(choice(id))
        regions.set(region, list)
    }
    for (const title of REGION_ORDER) {
        const zones = regions.get(title)
        if (zones?.length) groups.push({ title, zones: zones.sort(byOffset) })
    }
    return groups
}
