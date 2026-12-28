import { ScanProgressBar } from "@/app/(main)/_features/anime-library/_containers/scan-progress-bar"
import { ScannerModal } from "@/app/(main)/_features/anime-library/_containers/scanner-modal"
import { ErrorExplainer } from "@/app/(main)/_features/error-explainer/error-explainer"
import { IssueReport } from "@/app/(main)/_features/issue-report/issue-report"
import { LibraryExplorerDrawer } from "@/app/(main)/_features/library-explorer/library-explorer-drawer"
import { LibraryWatcher } from "@/app/(main)/_features/library-watcher/library-watcher"
import { MediaPreviewModal } from "@/app/(main)/_features/media/_containers/media-preview-modal"
import { MainSidebar } from "@/app/(main)/_features/navigation/main-sidebar"
import { GlobalPlaylistManager } from "@/app/(main)/_features/playlists/_containers/global-playlist-manager"
import { PlaylistListModal } from "@/app/(main)/_features/playlists/playlist-list-modal"
import { PluginManager } from "@/app/(main)/_features/plugin/plugin-manager"
import { PluginWebviewSlot } from "@/app/(main)/_features/plugin/webview/plugin-webviews"
import { ManualProgressTracking } from "@/app/(main)/_features/progress-tracking/manual-progress-tracking"
import { PlaybackManagerProgressTracking } from "@/app/(main)/_features/progress-tracking/playback-manager-progress-tracking"
import { SeaCommand } from "@/app/(main)/_features/sea-command/sea-command"
import { useChangelogTourListener } from "@/app/(main)/_features/tour/changelog-tour.tsx"

import { useAnimeCollectionLoader } from "@/app/(main)/_hooks/anilist-collection-loader"
import { useAnimeLibraryCollectionLoader } from "@/app/(main)/_hooks/anime-library-collection-loader"
import { useMangaCollectionLoader } from "@/app/(main)/_hooks/manga-collection-loader"
import { useMissingEpisodesLoader } from "@/app/(main)/_hooks/missing-episodes-loader"
import { useAnimeCollectionListener } from "@/app/(main)/_listeners/anilist-collection.listeners"
import { useAuthEventListeners } from "@/app/(main)/_listeners/auth.listeners.ts"
import { useAutoDownloaderItemListener } from "@/app/(main)/_listeners/autodownloader.listeners"
import { useExtensionListener } from "@/app/(main)/_listeners/extensions.listeners"
import { useExternalPlayerLinkListener } from "@/app/(main)/_listeners/external-player-link.listeners"
import { useMangaListener } from "@/app/(main)/_listeners/manga.listeners"
import { useMiscEventListeners } from "@/app/(main)/_listeners/misc-events.listeners"
import { useSyncListener } from "@/app/(main)/_listeners/sync.listeners"
import { useTorrentStreamListener } from "@/app/(main)/entry/_containers/torrent-stream/_lib/handle-torrent-stream"
import { PlaybackPlayPill } from "@/app/(main)/entry/_containers/torrent-stream/playback-play-pill"
import { EpisodeNotFoundCard } from "@/app/(main)/_features/stream-start/episode-not-found-card"
import { ChapterDownloadsDrawer } from "@/app/(main)/manga/_containers/chapter-downloads/chapter-downloads-drawer"
import { LoadingOverlayWithLogo } from "@/components/shared/loading-overlay-with-logo"
import { AppLayout, AppLayoutContent, AppLayoutSidebar, AppSidebarProvider } from "@/components/ui/app-layout"
import { usePathname, useRouter } from "@/lib/navigation"
import { __isElectronDesktop__ } from "@/types/constants"
import React from "react"
import { useServerStatus } from "../../_hooks/use-server-status"
import { useInvalidateQueriesListener } from "../../_listeners/invalidate-queries.listeners"
import { RateLimitLoader } from "../rate-limit-loader"
import { TopIndefiniteLoader } from "../top-indefinite-loader"

const MpvCoreLazyWrapper = React.lazy(() => import("@/app/(main)/_features/mpv-core/mpv-core-lazy-wrapper"))
const NativePlayerLazyWrapper = React.lazy(() => import("@/app/(main)/_features/native-player/native-player-lazy-wrapper"))

export const MainLayout = ({ children }: { children: React.ReactNode }) => {
    const serverStatus = useServerStatus()

    return (
        <>
            <Loader />
            {/* Garceslab Anime: the manga reader is parked (S-16a); its preference and source refresh
                syncs called parked routes on every page. */}
            <ScanProgressBar />
            <LibraryWatcher />
            <ScannerModal />
            <PlaylistListModal />
            <GlobalPlaylistManager />
            <ChapterDownloadsDrawer />
            <PlaybackPlayPill />
            <EpisodeNotFoundCard />
            <MediaPreviewModal />
            <PlaybackManagerProgressTracking />
            <ManualProgressTracking />
            <IssueReport />
            <ErrorExplainer />
            <SeaCommand />

            <PluginManager />
            {(__isElectronDesktop__) ? (
                <React.Suspense fallback={null}>
                    {serverStatus?.settings?.mediaPlayer?.mpvPrismEnabled ? (
                        <MpvCoreLazyWrapper />
                    ) : (
                        <NativePlayerLazyWrapper />
                    )}
                </React.Suspense>
            ) : (
                // Garceslab Anime (#100): the same player plays torrent and debrid streams in a
                // browser ("Play in the browser"), when the browser can play the release as it is.
                <React.Suspense fallback={null}>
                    <NativePlayerLazyWrapper />
                </React.Suspense>
            )}
            {/* Garceslab Anime: Nakama is parked (S-16c), so its manager and watch party chat aren't
                mounted: they would call the parked /api/v1/nakama routes. */}
            <TopIndefiniteLoader />
            <RateLimitLoader />
            {/* Garceslab Anime: no upstream announcement feed (constants.AnnouncementURL). */}
            <LibraryExplorerDrawer />
            <PluginWebviewSlot slot="fixed" />

            <AppSidebarProvider>
                <AppLayout withSidebar sidebarSize="slim">
                    <AppLayoutSidebar>
                        <MainSidebar />
                    </AppLayoutSidebar>
                    <AppLayout>
                        <AppLayoutContent>
                            {children}
                        </AppLayoutContent>
                    </AppLayout>
                </AppLayout>
            </AppSidebarProvider>
        </>
    )
}

function Loader() {
    /**
     * Data loaders
     */
    useAnimeLibraryCollectionLoader()
    useAnimeCollectionLoader()
    useMangaCollectionLoader()
    useMissingEpisodesLoader()

    /**
     * Websocket listeners
     */
    useAutoDownloaderItemListener()
    useAnimeCollectionListener()
    useMiscEventListeners()
    useExtensionListener()
    useMangaListener()
    useExternalPlayerLinkListener()
    useSyncListener()
    useInvalidateQueriesListener()
    useTorrentStreamListener()
    useChangelogTourListener()
    useAuthEventListeners()

    const serverStatus = useServerStatus()
    const router = useRouter()
    const pathname = usePathname()

    const [hasNavigated, setHasNavigated] = React.useState(false)

    // dumb fix for duplicated player
    const prevPathname = React.useRef(pathname)
    React.useEffect(() => {
        if (prevPathname.current !== pathname && pathname !== "/") {
            setHasNavigated(true)
        }
        prevPathname.current = pathname
    }, [pathname])

    React.useEffect(() => {
        if (!serverStatus?.isOffline && pathname.startsWith("/offline")) {
            router.push("/")
        }
    }, [serverStatus?.isOffline, pathname])

    if (serverStatus?.isOffline) {
        return <LoadingOverlayWithLogo />
    }

    return null
}
