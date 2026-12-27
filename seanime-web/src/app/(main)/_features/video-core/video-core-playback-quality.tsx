// Garceslab Anime (#100, plan §9.2): the settings menu's "Quality" and "Playback info" for a
// playback session (an episode the server repackages or converts). The menu's entries and the
// session come from the browser's player (native-player); hls.js tells which tier Auto plays.

import { directQualityOptions, sourceKbps, videoSize } from "@/app/(main)/_features/native-player/direct-quality"
import { nativePlayer_restartStreamAtom, nativePlayer_selectQualityAtom, nativePlayer_stateAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
import { restartApplies } from "@/app/(main)/_features/native-player/stream-restart"
import { __isElectronDesktop__ } from "@/types/constants"
import {
    chosenQuality,
    type PlaybackQuality,
    qualityLabel,
    qualityMenuOptions,
} from "@/app/(main)/_features/native-player/playback-quality"
import { vc_hlsPlayingLevel, vc_hlsQualityLevels } from "@/app/(main)/_features/video-core/video-core-hls"
import { VideoCoreMenuOption, VideoCoreSettingSelect } from "@/app/(main)/_features/video-core/video-core-menu"
import { useAtomValue } from "jotai"
import React from "react"
import { LuFilm, LuInfo } from "react-icons/lu"

export const PLAYBACK_QUALITY_MENU_TITLE = "Quality"
export const PLAYBACK_INFO_MENU_TITLE = "Playback info"

/** The tier playing now, from hls.js ("720p"; null before the first one). */
function usePlayingTier(): string | null {
    const levels = useAtomValue(vc_hlsQualityLevels)
    const playing = useAtomValue(vc_hlsPlayingLevel)
    const level = levels.find(l => l.index === playing)
    return level?.tier ?? null
}

/** Shown in "Playback info" during direct play. */
export const DIRECT_PLAY_REASON = "This browser plays the file as it is (direct play)"

/**
 * The quality menu: the playback session's, or during a debrid episode's direct play the one
 * built from the file (owner decision 2026-12-27: picking another quality starts it again through
 * the server). null when there is none (torrent and local files played directly, the desktop app).
 */
export function useVideoCorePlaybackQuality() {
    const state = useAtomValue(nativePlayer_stateAtom)
    const select = useAtomValue(nativePlayer_selectQualityAtom)
    const restart = useAtomValue(nativePlayer_restartStreamAtom)
    const playingTier = usePlayingTier()
    const session = state.playbackInfo ? state.session : null
    const info = state.playbackInfo
    const direct = !session && !__isElectronDesktop__ && restartApplies(restart, info, false)
    return React.useMemo(() => {
        if (session) {
            const { decision, requested, switching } = session
            const chosen = chosenQuality(decision, requested)
            return {
                switching,
                chosen,
                label: switching ? "Changing..." : qualityLabel(chosen, playingTier, decision),
                options: qualityMenuOptions(decision, requested, playingTier),
                notice: decision.notice || "",
                reasons: decision.reasons ?? [],
                select: (q: PlaybackQuality) => select?.(q),
            }
        }
        if (direct && info) {
            return {
                switching: false,
                chosen: "original" as PlaybackQuality,
                label: "Original",
                options: directQualityOptions(videoSize(info.mkvMetadata), sourceKbps(info.contentLength, info.mkvMetadata?.duration)),
                notice: "",
                reasons: [DIRECT_PLAY_REASON],
                select: (q: PlaybackQuality) => select?.(q),
            }
        }
        return null
    }, [session, direct, info, playingTier, select])
}

/** The entries in the settings menu's first page. */
export function VideoCorePlaybackQualityOptions() {
    const quality = useVideoCorePlaybackQuality()
    if (!quality) return null
    return (
        <>
            {quality.options.length > 1 && (
                <VideoCoreMenuOption title={PLAYBACK_QUALITY_MENU_TITLE} icon={LuFilm} value={quality.label} />
            )}
            <VideoCoreMenuOption title={PLAYBACK_INFO_MENU_TITLE} icon={LuInfo} />
        </>
    )
}

/** Their pages. */
export function VideoCorePlaybackQualitySubmenus() {
    const quality = useVideoCorePlaybackQuality()
    if (!quality) return null
    return (
        <>
            <VideoCoreMenuOption title={PLAYBACK_QUALITY_MENU_TITLE} icon={LuFilm}>
                <VideoCoreSettingSelect
                    options={quality.options}
                    onValueChange={(v: PlaybackQuality) => quality.select(v)}
                    value={quality.chosen}
                />
                {!!quality.notice && (
                    <p className="text-sm text-[--muted] max-w-72 p-2" data-vc-element="playback-quality-notice">{quality.notice}</p>
                )}
            </VideoCoreMenuOption>
            <VideoCoreMenuOption title={PLAYBACK_INFO_MENU_TITLE} icon={LuInfo}>
                <div className="text-sm max-w-80 p-2 space-y-2" data-vc-element="playback-info">
                    <p>
                        <span className="text-[--muted]">Quality: </span>
                        {quality.label}
                    </p>
                    {!!quality.notice && <p data-vc-element="playback-info-notice">{quality.notice}</p>}
                    {!!quality.reasons.length && (
                        <ul className="list-disc pl-4 space-y-1 text-[--muted]" data-vc-element="playback-info-reasons">
                            {quality.reasons.map(reason => <li key={reason}>{reason}</li>)}
                        </ul>
                    )}
                </div>
            </VideoCoreMenuOption>
        </>
    )
}
