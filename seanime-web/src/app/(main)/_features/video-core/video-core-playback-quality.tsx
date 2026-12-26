// Garceslab Anime (#100, plan §9.2): the settings menu's "Quality" and "Playback info" for a
// playback session (an episode the server repackages or converts). The menu's entries and the
// session come from the browser's player (native-player); hls.js tells which tier Auto plays.

import { nativePlayer_selectQualityAtom, nativePlayer_stateAtom } from "@/app/(main)/_features/native-player/native-player.atoms"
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

/** The session's quality menu, or null when the player isn't playing a playback session. */
export function useVideoCorePlaybackQuality() {
    const state = useAtomValue(nativePlayer_stateAtom)
    const select = useAtomValue(nativePlayer_selectQualityAtom)
    const playingTier = usePlayingTier()
    const session = state.playbackInfo ? state.session : null
    return React.useMemo(() => {
        if (!session) return null
        const { decision, requested, switching } = session
        const chosen = chosenQuality(decision, requested)
        return {
            decision,
            switching,
            chosen,
            label: switching ? "Changing..." : qualityLabel(chosen, playingTier, decision),
            options: qualityMenuOptions(decision, requested, playingTier),
            notice: decision.notice || "",
            select: (q: PlaybackQuality) => select?.(q),
        }
    }, [session, playingTier, select])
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
    const { decision } = quality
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
                    {!!decision.reasons?.length && (
                        <ul className="list-disc pl-4 space-y-1 text-[--muted]" data-vc-element="playback-info-reasons">
                            {decision.reasons.map(reason => <li key={reason}>{reason}</li>)}
                        </ul>
                    )}
                </div>
            </VideoCoreMenuOption>
        </>
    )
}
