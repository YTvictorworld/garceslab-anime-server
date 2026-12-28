import { getMyPlayerPrefsRequest, patchMyPlayerPrefsRequest } from "@/api/hooks/profiles.hooks"
import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { mediaCoreDefaultPreferences, MediaCorePreferences, mediaCorePreferencesAtom } from "@/app/(main)/_features/media-core/media-core-preferences"
import { vc_settingsRaw, VideoCoreSettings } from "@/app/(main)/_features/video-core/video-core.atoms"
import { migrateSubtitleDefault } from "@/app/(main)/_features/video-core/video-core-subtitle-default"
import { applyLoadedTimeZone, enterProfileTimeZone, type ProfileTimeZoneLoad, timeZoneEditsAtom, timeZoneSettingAtom } from "@/lib/time-zone/profile-time-zone"
import { useAtom, useAtomValue, useStore } from "jotai"
import React from "react"

const SAVE_DELAY_MS = 1500

/**
 * Garceslab Anime (phase 4): the web player's preferences follow the profile.
 * On entering a profile, its saved preferences replace this browser's; a
 * profile that has none yet takes this browser's as its first copy. Later
 * changes are saved back after a short pause. Rendered inside the per-profile
 * remount of ProfilesGate, so it starts again on every profile switch.
 *
 * Garceslab Anime: the Time zone setting (airing times, the Schedule) is
 * saved here too, as `web.timeZone`. It lives in this tab's memory only
 * (profile-time-zone.ts): entering a profile resets it to Automatic before the
 * load (a failed load stays on Automatic, never the previous profile's zone),
 * the profile's zone applies when it arrives, and a zone the viewer picked while
 * it was loading is kept and saved.
 */
export function ProfilePlayerPrefsSync({ profileId }: { profileId: number }) {
    const password = useAtomValue(serverAuthTokenAtom)
    const [videoCore, setVideoCore] = useAtom(vc_settingsRaw)
    const [mediaCore, setMediaCore] = useAtom(mediaCorePreferencesAtom)
    const timeZone = useAtomValue(timeZoneSettingAtom)
    const store = useStore()
    const timeZoneLoad = React.useRef<ProfileTimeZoneLoad | null>(null)

    // Before the first paint of the profile: Automatic, not the previous profile's zone.
    React.useLayoutEffect(() => {
        timeZoneLoad.current = enterProfileTimeZone(store)
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [profileId])

    // The last values known to be on the server (JSON), null until loaded.
    const synced = React.useRef<{ videoCore: string, mediaCore: string, timeZone: string } | null>(null)
    const latest = React.useRef({ videoCore, mediaCore })
    latest.current = { videoCore, mediaCore }

    React.useEffect(() => {
        let cancelled = false
        synced.current = null
        getMyPlayerPrefsRequest(password)
            .then(prefs => {
                if (cancelled) return
                const web = prefs?.web
                const seed: { videoCore?: unknown, mediaCore?: unknown, timeZone?: string } = {}
                let nextVideoCore = latest.current.videoCore
                let nextMediaCore = latest.current.mediaCore
                if (web?.videoCore) {
                    const saved = web.videoCore as Partial<VideoCoreSettings>
                    // Garceslab Anime: the old English-only default moves to the Spanish-first one,
                    // once per profile (the marker is saved with the profile's settings).
                    const migrated = migrateSubtitleDefault(saved)
                    nextVideoCore = migrated ?? saved
                    setVideoCore(nextVideoCore)
                    if (migrated) seed.videoCore = migrated
                } else {
                    seed.videoCore = nextVideoCore
                }
                if (web?.mediaCore) {
                    nextMediaCore = { ...mediaCoreDefaultPreferences, ...(web.mediaCore as Partial<MediaCorePreferences>), version: 2 }
                    setMediaCore(nextMediaCore)
                } else {
                    seed.mediaCore = nextMediaCore
                }
                // The profile's zone, unless one was picked meanwhile: that pick is saved with the
                // seed (the save effect below doesn't run again by itself).
                const zone = applyLoadedTimeZone(store, timeZoneLoad.current ?? { editsAtStart: store.get(timeZoneEditsAtom) }, web?.timeZone)
                if (zone.save !== undefined) seed.timeZone = zone.save
                synced.current = { videoCore: JSON.stringify(nextVideoCore), mediaCore: JSON.stringify(nextMediaCore), timeZone: zone.value }
                if (seed.videoCore || seed.mediaCore || seed.timeZone !== undefined) {
                    void patchMyPlayerPrefsRequest({ web: seed as any }, password).catch(() => undefined)
                }
            })
            .catch(() => {
                // Old server or offline: keep the local preferences, don't save.
            })
        return () => {
            cancelled = true
        }
        // Once per profile (the component remounts on a switch).
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [profileId])

    React.useEffect(() => {
        if (!synced.current) return
        const v = JSON.stringify(videoCore)
        const m = JSON.stringify(mediaCore)
        const tz = typeof timeZone === "string" ? timeZone : ""
        if (v === synced.current.videoCore && m === synced.current.mediaCore && tz === synced.current.timeZone) return
        const timer = setTimeout(() => {
            const patch: { videoCore?: unknown, mediaCore?: unknown, timeZone?: string } = {}
            if (synced.current && v !== synced.current.videoCore) patch.videoCore = videoCore
            if (synced.current && m !== synced.current.mediaCore) patch.mediaCore = mediaCore
            if (synced.current && tz !== synced.current.timeZone) patch.timeZone = tz
            synced.current = { videoCore: v, mediaCore: m, timeZone: tz }
            void patchMyPlayerPrefsRequest({ web: patch as any }, password).catch(() => undefined)
        }, SAVE_DELAY_MS)
        return () => clearTimeout(timer)
    }, [videoCore, mediaCore, timeZone, password])

    return null
}
