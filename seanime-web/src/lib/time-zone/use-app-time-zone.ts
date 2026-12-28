import { appTimeZone, resolveTimeZone, type ResolvedTimeZone } from "@/lib/time-zone/time-zone"
import { readLocalTimeZone, timeZoneSettingAtom, writeLocalTimeZone } from "@/lib/time-zone/profile-time-zone"
import { useAtomValue, useStore } from "jotai"
import React from "react"

/**
 * Garceslab Anime: the Time zone setting (docs/features/web-seasons-and-time-zone.md): an IANA
 * name, or "" for Automatic (the browser's zone). It lives in this tab's memory
 * (profile-time-zone.ts); ProfilePlayerPrefsSync loads it from the profile and saves it back.
 */
export { timeZoneSettingAtom }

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

/**
 * A server without profiles: the setting is kept in this browser's localStorage, read once when
 * the app starts (no listener: another tab's change applies on its next load).
 */
export function LocalTimeZoneCopy() {
    const store = useStore()
    const value = useAtomValue(timeZoneSettingAtom)
    // The first commit still renders the value from before the read; it must not be written.
    const firstCommit = React.useRef(true)
    React.useLayoutEffect(() => {
        store.set(timeZoneSettingAtom, readLocalTimeZone())
    }, [store])
    React.useEffect(() => {
        if (firstCommit.current) {
            firstCommit.current = false
            return
        }
        writeLocalTimeZone(value)
    }, [value])
    return null
}
