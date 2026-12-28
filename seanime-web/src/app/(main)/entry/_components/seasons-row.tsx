import { AL_BaseAnime } from "@/api/generated/types"
import { useAnilistUserAnimeListData } from "@/app/(main)/_hooks/anilist-collection-loader"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { useAnimeFranchise } from "@/app/(main)/entry/_lib/use-anime-franchise"
import { SeaImage } from "@/components/shared/sea-image"
import { SeaLink } from "@/components/shared/sea-link"
import { cn } from "@/components/ui/core/styling"
import { FRANCHISE_GROUP_LABELS, type FranchiseEntry, type FranchiseMedia, franchiseProgressLabel } from "@/lib/seasons/franchise"
import React from "react"
import { RiSignalTowerLine } from "react-icons/ri"

/**
 * Garceslab Anime: the franchise's seasons, movies, OVAs and specials on the anime page, in order,
 * with the profile's progress on each (like the TV's seasons row). Built on the client from
 * AniList's relations (use-anime-franchise.ts). Nothing shows for an anime without related
 * entries. Seanime's "Relations" section below is kept.
 */
export function SeasonsRow({ media }: { media: AL_BaseAnime | undefined }) {
    const serverStatus = useServerStatus()
    const showAdult = !!serverStatus?.settings?.anilist?.enableAdultContent
    const current = media as FranchiseMedia | undefined
    const entries = useAnimeFranchise(current, { enabled: !!media?.id, showAdult })

    const scrollerRef = React.useRef<HTMLDivElement>(null)
    const currentRef = React.useRef<HTMLAnchorElement>(null)

    // The open entry is in view, even far into a long franchise.
    const currentIndex = entries.findIndex(entry => entry.current)
    React.useLayoutEffect(() => {
        const scroller = scrollerRef.current
        const card = currentRef.current
        if (!scroller || !card || currentIndex < 0) return
        const left = card.offsetLeft - scroller.offsetLeft - 16
        if (left > scroller.clientWidth / 2) scroller.scrollLeft = left
    }, [currentIndex, media?.id, entries.length])

    if (entries.length === 0) return null

    return (
        <section className="space-y-2 pt-6" aria-label="Seasons" data-anime-entry-seasons-row>
            <h3 className="text-lg font-semibold">All seasons, in order</h3>
            <div
                ref={scrollerRef}
                className="flex gap-3 overflow-x-auto pb-2 snap-x"
                data-anime-entry-seasons-row-list
            >
                {entries.map(entry => (
                    <SeasonCard
                        key={entry.media.id}
                        entry={entry}
                        ref={entry.current ? currentRef : undefined}
                    />
                ))}
            </div>
        </section>
    )
}

const SeasonCard = React.forwardRef<HTMLAnchorElement, { entry: FranchiseEntry }>(function SeasonCard({ entry }, ref) {
    const { media } = entry
    const listData = useAnilistUserAnimeListData(media.id)
    const title = media.title?.userPreferred ?? media.title?.english ?? media.title?.romaji ?? "Untitled"
    const progress = franchiseProgressLabel(listData, media.episodes)
    const releasing = media.status === "RELEASING"
    const notYet = media.status === "NOT_YET_RELEASED"
    const heading = [entry.label, entry.year].filter(Boolean).join(" · ")
    const cover = media.coverImage?.medium ?? media.coverImage?.large
    const statusLine = progress ?? (releasing ? "Releasing" : notYet ? "Not yet released" : undefined)

    return (
        <div className="flex-none w-[16rem] snap-start" data-anime-entry-seasons-row-item data-current={entry.current}>
            <p className="h-5 mb-1 text-xs font-bold uppercase tracking-wider text-[--muted] truncate">
                {entry.groupStart ? FRANCHISE_GROUP_LABELS[entry.group] : ""}
            </p>
            <SeaLink
                ref={ref}
                href={`/entry?id=${media.id}`}
                aria-current={entry.current ? "page" : undefined}
                title={`${heading}: ${title}`}
                className={cn(
                    "flex h-[5.5rem] overflow-hidden rounded-[--radius-md] border-2 transition-colors",
                    entry.current
                        ? "border-[--brand] bg-brand-500/20"
                        : "border-transparent bg-gray-900 hover:bg-gray-800 hover:border-gray-600",
                )}
            >
                <div className="relative w-[3.8rem] flex-none bg-gray-950">
                    {cover && <SeaImage src={cover} alt="" fill className="object-cover" />}
                </div>
                <div className="flex flex-col justify-center min-w-0 px-3 gap-0.5">
                    <p className={cn("flex items-center gap-1.5 font-bold text-sm truncate", entry.current ? "text-brand-200" : "text-white")}>
                        {(releasing || notYet) && <RiSignalTowerLine className={cn("flex-none", releasing ? "text-brand-200" : "text-[--muted]")} />}
                        <span className="truncate">{heading}</span>
                    </p>
                    <p className="text-sm text-gray-300 truncate">{title}</p>
                    {statusLine && (
                        <p
                            className={cn(
                                "text-xs font-semibold truncate",
                                listData?.status === "COMPLETED" ? "text-green-300" : "text-[--muted]",
                            )}
                        >
                            {statusLine}
                        </p>
                    )}
                </div>
            </SeaLink>
        </div>
    )
})
