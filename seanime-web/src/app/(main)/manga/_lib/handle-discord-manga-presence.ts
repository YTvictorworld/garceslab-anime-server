import { AL_BaseManga } from "@/api/generated/types"
import { useCancelDiscordActivity, useSetDiscordMangaActivity } from "@/api/hooks/discord.hooks"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"

import { __manga_selectedChapterAtom } from "@/app/(main)/manga/_lib/handle-chapter-reader"
import { useAtomValue } from "jotai/react"
import React from "react"

const DISCORD_PRESENCE_PARKED = true

export function useDiscordMangaPresence(entry: { media?: AL_BaseManga } | undefined) {
    const serverStatus = useServerStatus()
    const currentChapter = useAtomValue(__manga_selectedChapterAtom)

    const { mutate } = useSetDiscordMangaActivity()
    const { mutate: cancelActivity } = useCancelDiscordActivity()

    React.useEffect(() => {
        // Garceslab Anime: Discord rich presence is parked on the server (S-16a); its routes
        // answer 501, so don't call them even if Discord was enabled in saved settings.
        if (DISCORD_PRESENCE_PARKED) return
        if (serverStatus?.isOffline) return
        if (
            serverStatus?.settings?.discord?.enableRichPresence &&
            serverStatus?.settings?.discord?.enableMangaRichPresence
        ) {

            if (currentChapter && entry && entry.media) {
                mutate({
                    mediaId: entry.media?.id ?? 0,
                    title: entry.media?.title?.userPreferred || entry.media?.title?.romaji || entry.media?.title?.english || "Reading",
                    image: entry.media?.coverImage?.large || entry.media?.coverImage?.medium || "",
                    chapter: currentChapter.chapterNumber,
                })
            }

            if (!currentChapter) {
                cancelActivity()
            }
        }
    }, [currentChapter, entry])
}
