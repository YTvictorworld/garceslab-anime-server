import { appTimeZone, resolveTimeZone, type ResolvedTimeZone } from "@/lib/time-zone/time-zone"
import { useAtomValue } from "jotai"
import { atomWithStorage } from "jotai/utils"
import React from "react"

/**
 * Garceslab Anime: the profile's Time zone setting (docs/features/web-seasons-and-time-zone.md): an IANA name,
 * or "" for Automatic (the browser's zone). ProfilePlayerPrefsSync loads it from the profile's web
 * player preferences on entering a profile and saves changes back, so it follows the profile; this
 * browser keeps a copy for servers without profiles. The rules are in time-zone.ts.
 */
export const timeZoneSettingAtom = atomWithStorage<string>("garceslab-time-zone", "", undefined, { getOnInit: true })

/** The saved setting: an IANA name, or "" for Automatic. */
export function useTimeZoneSetting(): string {
    const value = useAtomValue(timeZoneSettingAtom)
    return typeof value === "string" ? value : ""
}

/** The zone every airing time and "which day" uses (undefined = the browser's own). */
export function useAppTimeZone(): string | undefined {
    return appTimeZone(useTimeZoneSetting())
}

/** The setting resolved, with where the zone comes from (for Settings). */
export function useResolvedTimeZone(): ResolvedTimeZone {
    const setting = useTimeZoneSetting()
    return React.useMemo(() => resolveTimeZone({ setting }), [setting])
}
