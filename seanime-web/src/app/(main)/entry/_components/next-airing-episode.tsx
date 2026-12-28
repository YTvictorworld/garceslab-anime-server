import { AL_BaseAnime } from "@/api/generated/types"
import { cn } from "@/components/ui/core/styling"
import { ThemeMediaPageInfoBoxSize, useThemeSettings } from "@/lib/theme/theme-hooks"
import { formatClock, formatWeekday } from "@/lib/time-zone/time-zone"
import { useAppTimeZone } from "@/lib/time-zone/use-app-time-zone"
import { addSeconds, formatDistanceToNow } from "date-fns"
import React from "react"
import { BiCalendarAlt } from "react-icons/bi"

export function NextAiringEpisode(props: { media: AL_BaseAnime }) {
    // Garceslab Anime: the day and time in the profile's Time zone setting.
    const timeZone = useAppTimeZone()
    const airingMs = props.media.nextAiringEpisode?.airingAt
        ? props.media.nextAiringEpisode.airingAt * 1000
        : addSeconds(new Date(), props.media.nextAiringEpisode?.timeUntilAiring || 0).getTime()
    const distance = formatDistanceToNow(new Date(airingMs), { addSuffix: true })
    const day = `${formatWeekday(airingMs, timeZone)}, ${formatClock(airingMs, timeZone, { hour12: true })}`
    const ts = useThemeSettings()
    return <>
        {!!props.media.nextAiringEpisode && (
            <div
                className={cn(
                    "flex gap-2 items-center justify-center text-lg",
                    ts.mediaPageBannerInfoBoxSize === ThemeMediaPageInfoBoxSize.Fluid && "justify-start",
                )}
            >
                <span className="font-semibold">Episode {props.media.nextAiringEpisode?.episode}</span> {distance}
                <BiCalendarAlt className="text-lg text-[--muted]" />
                <span className="text-[--muted]">{day}</span>
            </div>
        )}
    </>
}
