import { useAnilistListRecentAiringAnime } from "@/api/hooks/anilist.hooks"
import { SeaContextMenu } from "@/app/(main)/_features/context-menu/sea-context-menu"
import { useMediaPreviewModal } from "@/app/(main)/_features/media/_containers/media-preview-modal"
import { SeaImage } from "@/components/shared/sea-image"
import { SeaLink } from "@/components/shared/sea-link"
import { ContextMenuGroup, ContextMenuItem, ContextMenuLabel, ContextMenuTrigger } from "@/components/ui/context-menu"
import { LoadingSpinner } from "@/components/ui/loading-spinner"
import { Separator } from "@/components/ui/separator"
import { useRouter } from "@/lib/navigation"
import { dayKey, formatClock } from "@/lib/time-zone/time-zone"
import { useAppTimeZone } from "@/lib/time-zone/use-app-time-zone"
import { format, parseISO, subDays } from "date-fns"
import { addDays } from "date-fns/addDays"
import React from "react"
import { LuDock, LuEye } from "react-icons/lu"


/** Yesterday, today and the next 13 days. */
const DAYS_SHOWN = 15

export function DiscoverAiringSchedule() {
    const { data, isLoading } = useAnilistListRecentAiringAnime({
        page: 1,
        perPage: 50,
        airingAt_lesser: Math.floor(addDays(new Date(), 14).getTime() / 1000),
        airingAt_greater: Math.floor(subDays(new Date(), 2).getTime() / 1000),
        notYetAired: true,
        sort: ["TIME"],
    })
    const { data: data2, isLoading: isLoading2 } = useAnilistListRecentAiringAnime({
        page: 2,
        perPage: 50,
        airingAt_lesser: Math.floor(addDays(new Date(), 14).getTime() / 1000),
        airingAt_greater: Math.floor(subDays(new Date(), 2).getTime() / 1000),
        notYetAired: true,
        sort: ["TIME"],
    })

    const media = React.useMemo(() => [...(data?.Page?.airingSchedules?.filter(item => item?.media?.isAdult === false
        && item?.media?.type === "ANIME"
        && item?.media?.countryOfOrigin === "JP"
        && item?.media?.format !== "TV_SHORT",
    ).filter(Boolean) || []),
        ...(data2?.Page?.airingSchedules?.filter(item => item?.media?.isAdult === false
            && item?.media?.type === "ANIME"
            && item?.media?.countryOfOrigin === "JP"
            && item?.media?.format !== "TV_SHORT",
        ).filter(Boolean) || []),
    ], [isLoading, isLoading2])

    const router = useRouter()
    const { setPreviewModalMediaId } = useMediaPreviewModal()

    // Garceslab Anime: days and times in the profile's Time zone setting (the browser's zone on
    // Automatic): yesterday to 13 days ahead in that zone, the days the request above covers in
    // full (it asks from 2 days ago to 14 days ahead).
    const timeZone = useAppTimeZone()

    const days = React.useMemo(() => {
        const todayKey = dayKey(Date.now(), timeZone)
        const [year, month, date] = todayKey.split("-").map(Number)
        // Calendar days as "yyyy-MM-dd" (UTC arithmetic, so daylight saving doesn't skip one).
        const keys = Array.from({ length: DAYS_SHOWN }, (_, index) => new Date(Date.UTC(year, month - 1, date - 1 + index)).toISOString().slice(0, 10))

        return keys.map(key => {
            const upcomingMedia = media.filter((item) => !!item?.airingAt && dayKey(item.airingAt * 1000, timeZone) === key).map((item) => {
                return {
                    id: item.id + item?.episode!,
                    name: item.media?.title?.userPreferred,
                    time: formatClock(item.airingAt * 1000, timeZone, { hour12: true }),
                    datetime: new Date(item.airingAt * 1000).toISOString(),
                    href: `/entry?id=${item.id}`,
                    media: item.media,
                    episode: item?.media?.nextAiringEpisode?.episode || 1,
                }
            })

            return {
                date: key,
                isToday: key === todayKey,
                isSelected: false,
                events: upcomingMedia,
            }
        })
    }, [media, timeZone])

    if (isLoading || isLoading2) return <LoadingSpinner />

    if (!data?.Page?.airingSchedules?.length) return null

    return (
        <div className="space-y-4 z-[5] relative" data-discover-airing-schedule-container>
            <h2 className="text-center">Airing Schedule</h2>
            <div className="space-y-6">
                {days.map((day, index) => {
                    if (day.events.length === 0) return null
                    return (
                        <React.Fragment key={day.date}>
                            <div className="flex flex-col gap-2">
                                <div className="flex items-center gap-2">
                                    <h3 className="font-semibold">{format(parseISO(day.date), "EEEE, PP")}</h3>
                                    {day.isToday && <span className="text-[--muted]">Today</span>}
                                </div>
                                <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
                                    {day.events?.toSorted((a, b) => a.datetime.localeCompare(b.datetime))?.map((event, index) => {
                                        return (
                                            <React.Fragment key={event.id}>
                                                <SeaContextMenu
                                                    content={<ContextMenuGroup>
                                                        <ContextMenuLabel className="text-[--muted] line-clamp-2 py-0 my-2">
                                                            {event.media?.title?.userPreferred}
                                                        </ContextMenuLabel>
                                                        <ContextMenuItem
                                                            onClick={() => {
                                                                setPreviewModalMediaId(event.media?.id || 0, "anime")
                                                            }}
                                                        >
                                                            <LuEye /> Preview
                                                        </ContextMenuItem>
                                                        <ContextMenuItem
                                                            onClick={() => {
                                                                router.push(`/entry?id=${event.media?.id}`)
                                                            }}
                                                        >
                                                            <LuDock /> Open page
                                                        </ContextMenuItem>
                                                    </ContextMenuGroup>}
                                                >
                                                    <ContextMenuTrigger>
                                                        <div
                                                            key={String(`${event.id}${index}`)}
                                                            className="flex gap-3 bg-[--background] rounded-[--radius-md] p-2"
                                                        >
                                                            <div
                                                                className="w-[5rem] h-[5rem] rounded-[--radius] flex-none object-cover object-center overflow-hidden relative"
                                                            >
                                                                <SeaImage
                                                                    src={event.media?.coverImage?.large || event.media?.bannerImage || "/no-cover.png"}
                                                                    alt="banner"
                                                                    fill
                                                                    quality={80}
                                                                    priority
                                                                    sizes="20rem"
                                                                    className="object-cover object-center"
                                                                />
                                                            </div>

                                                            <div className="space-y-1">
                                                                <SeaLink
                                                                    href={`/entry?id=${event.media?.id}`}
                                                                    className="font-medium tracking-wide line-clamp-1"
                                                                >{event.media?.title?.userPreferred}</SeaLink>

                                                                <p className="text-[--muted]">
                                                                    Ep {event.episode} airing at {event.time}
                                                                </p>
                                                            </div>
                                                        </div>
                                                    </ContextMenuTrigger>
                                                </SeaContextMenu>
                                            </React.Fragment>
                                        )
                                    })}
                                </div>
                            </div>
                            {!!days[index + 1]?.events?.length && <Separator />}
                        </React.Fragment>
                    )
                })}
            </div>
        </div>
    )
}
