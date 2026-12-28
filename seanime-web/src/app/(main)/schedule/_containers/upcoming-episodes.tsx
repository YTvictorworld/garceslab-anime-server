import { useGetAnimeCollection } from "@/api/hooks/anilist.hooks"
import { useGetUpcomingEpisodes } from "@/api/hooks/anime_entries.hooks.ts"
import { __anilist_userAnimeListDataAtom } from "@/app/(main)/_atoms/anilist.atoms"
import { EpisodeCard } from "@/app/(main)/_features/anime/_components/episode-card"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { AppLayoutStack } from "@/components/ui/app-layout"
import { Carousel, CarouselContent, CarouselDotButtons, CarouselItem } from "@/components/ui/carousel"
import { useRouter } from "@/lib/navigation"
import { useMissingEpisodeSpoilers } from "@/lib/theme/anime-spoilers"
import { useThemeSettings } from "@/lib/theme/theme-hooks"
import { formatAiringTime } from "@/lib/time-zone/time-zone"
import { useAppTimeZone } from "@/lib/time-zone/use-app-time-zone"
import { formatTimeUntil, hasAired, nextLabelUpdateDelay, pickUpcomingEpisodes } from "@/lib/upcoming/upcoming-episodes"
import { useAtomValue } from "jotai"
import React from "react"

/**
 * The current time, redrawn when the soonest countdown needs it: each minute, or the moment an
 * episode airs.
 */
function useCountdownNow(airingTimes: number[]) {
    const [now, setNow] = React.useState(() => Date.now())
    React.useEffect(() => {
        const delays = airingTimes.map(airingAt => nextLabelUpdateDelay(airingAt, now)).filter((delay): delay is number => delay !== null)
        if (!delays.length) return
        const timer = setTimeout(() => setNow(Date.now()), Math.min(...delays))
        return () => clearTimeout(timer)
    }, [airingTimes.join(","), now])
    return now
}

/**
 * @description
 * Displays a carousel of upcoming episodes based on the user's anime list.
 *
 * Garceslab Anime: like the TV's, only the airing shows on the "Watching" list you are caught up
 * on, soonest first, with a live countdown and the airing time in the profile's Time zone setting.
 */
export function UpcomingEpisodes() {
    const serverStatus = useServerStatus()
    const router = useRouter()
    const ts = useThemeSettings()
    const spoilerActive = useMissingEpisodeSpoilers(ts)

    const { data: animeCollection } = useGetAnimeCollection()

    const { data } = useGetUpcomingEpisodes()
    const listData = useAtomValue(__anilist_userAnimeListDataAtom)
    const allowAdult = !!serverStatus?.settings?.anilist?.enableAdultContent
    const timeZone = useAppTimeZone()

    const episodes = React.useMemo(() => pickUpcomingEpisodes(data?.episodes, listData, { allowAdult }),
        [data?.episodes, listData, allowAdult])
    const now = useCountdownNow(episodes.map(item => item.airingAt))

    if (!episodes.length) return null

    return (
        <AppLayoutStack>
            {episodes.length > 0 && (
                <>
                    <div>
                        <h2>Upcoming episodes</h2>
                        <p className="text-[--muted]">Shows you are watching and caught up on</p>
                    </div>

                    <Carousel
                        className="w-full max-w-full"
                        gap="md"
                        opts={{
                            align: "start",
                        }}
                        autoScroll
                    >
                        <CarouselDotButtons />
                        <CarouselContent>
                            {episodes.map(item => {
                                return (
                                    <CarouselItem
                                        key={item.mediaId}
                                        className="md:basis-1/2 lg:basis-1/3 2xl:basis-1/4 min-[2000px]:basis-1/5"
                                    >
                                        <EpisodeCard
                                            key={item.mediaId}
                                            image={item.episodeMetadata?.image || item.baseAnime?.bannerImage || item.baseAnime?.coverImage?.large}
                                            spoilerSafeImage={item.baseAnime?.bannerImage || item.baseAnime?.coverImage?.extraLarge || item.baseAnime?.coverImage?.large}
                                            topTitle={item?.baseAnime?.title?.userPreferred}
                                            isAdult={item.baseAnime?.isAdult}
                                            spoilerMode="replace"
                                            spoilerActive={spoilerActive}
                                            title={`Episode ${item.episodeNumber}`}
                                            meta={hasAired(item.airingAt, now)
                                                ? "Out now"
                                                : `${formatTimeUntil(item.airingAt, now)} · ${formatAiringTime(item.airingAt, timeZone)}`}
                                            imageClass="opacity-50"
                                            actionIcon={null}
                                            onClick={() => {
                                                router.push(`/entry?id=${item.mediaId}`)
                                            }}
                                            anime={{
                                                id: item.mediaId,
                                                image: item.baseAnime?.coverImage?.large,
                                                title: item?.baseAnime?.title?.userPreferred,
                                            }}
                                        />
                                    </CarouselItem>
                                )
                            })}
                        </CarouselContent>
                    </Carousel>
                </>
            )}
        </AppLayoutStack>
    )
}
