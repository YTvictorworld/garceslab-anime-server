import { Combobox, ComboboxOption } from "@/components/ui/combobox"
import { AUTOMATIC_TIME_ZONE, resolveTimeZone, timeZoneGroups, timeZoneSettingLabel } from "@/lib/time-zone/time-zone"
import { chooseTimeZoneAtom } from "@/lib/time-zone/profile-time-zone"
import { useResolvedTimeZone } from "@/lib/time-zone/use-app-time-zone"
import { useSetAtom } from "jotai"
import React from "react"

const AUTOMATIC_VALUE = "__automatic__"

/**
 * Garceslab Anime: the Time zone setting (Settings → User Interface, and the
 * Schedule's options). The Schedule, the airing schedule, "Episode N in 3
 * days · Wednesday" and the Upcoming cards use it. It follows the profile
 * (ProfilePlayerPrefsSync); Automatic is the browser's own zone.
 */
export function TimeZoneSetting({ label = "Time zone", help = true }: { label?: string, help?: boolean }) {
    const setSetting = useSetAtom(chooseTimeZoneAtom)
    const resolved = useResolvedTimeZone()
    const current = resolved.source === "setting" ? resolved.zone! : AUTOMATIC_TIME_ZONE

    // Offsets change with daylight saving; computed when the list is shown.
    const options = React.useMemo<ComboboxOption[]>(() => {
        const now = Date.now()
        const automatic = timeZoneSettingLabel(resolveTimeZone({ setting: AUTOMATIC_TIME_ZONE }), now)
        const ret: ComboboxOption[] = [{ value: AUTOMATIC_VALUE, label: automatic, textValue: `${automatic} automatic browser` }]
        const seen = new Set<string>()
        for (const group of timeZoneGroups({ now, current: current || null })) {
            for (const zone of group.zones) {
                if (seen.has(zone.id)) continue
                seen.add(zone.id)
                const text = `${zone.city} (${zone.offsetLabel})`
                ret.push({
                    value: zone.id,
                    label: <span className="flex justify-between gap-2 w-full">
                        <span className="truncate">{text}</span>
                        <span className="text-[--muted] text-xs truncate">{group.title === "Suggested" ? zone.id : group.title}</span>
                    </span>,
                    textValue: `${text} ${zone.id} ${group.title}`,
                })
            }
        }
        return ret
    }, [current])

    return (
        <div className="space-y-1" data-time-zone-setting>
            <Combobox
                label={label}
                emptyMessage="No time zone found"
                placeholder="Search a city or zone"
                options={options}
                value={[current || AUTOMATIC_VALUE]}
                onValueChange={value => {
                    const next = value[0]
                    setSetting(!next || next === AUTOMATIC_VALUE ? AUTOMATIC_TIME_ZONE : next)
                }}
                help={help ? "Airing times and the Schedule's days are shown in this zone. It follows your profile." : undefined}
            />
            {resolved.ignoredSetting && (
                <p className="text-sm text-[--orange]">
                    This browser doesn't know "{resolved.ignoredSetting}"; times use the browser's zone.
                </p>
            )}
        </div>
    )
}
