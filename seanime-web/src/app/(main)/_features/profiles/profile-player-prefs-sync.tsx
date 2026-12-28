import { getMyPlayerPrefsRequest, patchMyPlayerPrefsRequest } from "@/api/hooks/profiles.hooks"
import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { MEDIA_CORE_PREFERENCES_KEY, mediaCoreDefaultPreferences, mediaCorePreferencesAtom } from "@/app/(main)/_features/media-core/media-core-preferences"
import {
    changedSharedPrefs,
    localSharedPrefs,
    planProfilePrefsLoad,
    snapshotWithReceived,
    type SyncedSnapshot,
    type SharedPrefs,
    withoutSharedMediaCore,
    withoutSharedVideoCore,
} from "@/app/(main)/_features/profiles/profile-shared-prefs"
import { VC_SETTINGS_KEY, vc_initialSettings, vc_settingsRaw } from "@/app/(main)/_features/video-core/video-core.atoms"
import { migrateSubtitleDefault } from "@/app/(main)/_features/video-core/video-core-subtitle-default"
import { holdProfileTab, onValueFromProfileTab, quietly } from "@/lib/storage/other-tabs"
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
 * Garceslab Anime (#393): the subtitle and audio languages, "Skip filler and
 * recaps" and the time zone are shared with the profile's TV: they are read
 * from and saved to the profile's `shared` section, and left out of what is
 * saved in the web section (profile-shared-prefs.ts). One the profile doesn't
 * have yet shows the player's default (never this browser's stored value,
 * which may be another profile's) and is saved when the viewer changes it.
 *
 * Garceslab Anime: the Time zone setting (airing times, the Schedule) lives in
 * this tab's memory only (profile-time-zone.ts): entering a profile resets it
 * to Automatic before the load (a failed load stays on Automatic, never the
 * previous profile's zone), the profile's zone applies when it arrives, and a
 * zone the viewer picked while it was loading is kept and saved.
 *
 * Garceslab Anime (#390): while this runs, the player settings follow only the
 * tabs on the same profile (lib/storage/other-tabs.ts), so a tab on another
 * profile can't change, and save, this profile's settings.
 */
export function ProfilePlayerPrefsSync({ profileId }: { profileId: number }) {
    const password = useAtomValue(serverAuthTokenAtom)
    const [videoCore, setVideoCore] = useAtom(vc_settingsRaw)
    const [mediaCore, setMediaCore] = useAtom(mediaCorePreferencesAtom)
    const timeZone = useAtomValue(timeZoneSettingAtom)
    const store = useStore()
    const timeZoneLoad = React.useRef<ProfileTimeZoneLoad | null>(null)

    // Before the first paint of the profile: Automatic, not the previous profile's zone; and
    // other tabs' player settings are no longer followed (#390).
    React.useLayoutEffect(() => {
        timeZoneLoad.current = enterProfileTimeZone(store)
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [profileId])
    React.useLayoutEffect(() => holdProfileTab(profileId), [profileId])

    // The last values known to be on the server, null until loaded: the web section's objects
    // (JSON, without the shared fields) and the shared settings.
    const synced = React.useRef<SyncedSnapshot | null>(null)
    const latest = React.useRef({ videoCore, mediaCore })
    latest.current = { videoCore, mediaCore }

    React.useEffect(() => {
        let cancelled = false
        synced.current = null
        getMyPlayerPrefsRequest(password)
            .then(prefs => {
                if (cancelled) return
                const shared = prefs?.shared
                const plan = planProfilePrefsLoad({
                    web: prefs?.web,
                    shared,
                    localVideoCore: latest.current.videoCore,
                    localMediaCore: latest.current.mediaCore,
                    videoCoreDefaults: vc_initialSettings,
                    mediaCoreDefaults: mediaCoreDefaultPreferences,
                    migrateSubtitleDefault,
                })
                const nextVideoCore = plan.videoCore
                const nextMediaCore = plan.mediaCore
                // Loaded from the profile: not announced to the other tabs (they have it already).
                quietly(() => {
                    setVideoCore(nextVideoCore)
                    setMediaCore(nextMediaCore)
                })
                const sharedSeed: SharedPrefs = { ...plan.seedShared }

                // The profile's zone, unless one was picked meanwhile: that pick is saved with the
                // seed (the save effect below doesn't run again by itself). Automatic needs no copy.
                const zone = applyLoadedTimeZone(store, timeZoneLoad.current ?? { editsAtStart: store.get(timeZoneEditsAtom) }, shared?.timeZone)
                if (zone.save !== undefined) sharedSeed.timeZone = zone.save
                const local = localSharedPrefs({ ...vc_initialSettings, ...nextVideoCore }, nextMediaCore, zone.value)

                synced.current = {
                    videoCore: JSON.stringify(withoutSharedVideoCore(nextVideoCore)),
                    mediaCore: JSON.stringify(withoutSharedMediaCore(nextMediaCore)),
                    shared: local,
                }
                const patch: { shared?: SharedPrefs, web?: typeof plan.seedWeb } = {}
                if (plan.seedWeb.videoCore || plan.seedWeb.mediaCore) patch.web = plan.seedWeb
                if (Object.keys(sharedSeed).length > 0) patch.shared = sharedSeed
                if (patch.web || patch.shared) {
                    void patchMyPlayerPrefsRequest(patch as any, password).catch(() => undefined)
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

    // A value another tab on this profile saved: it is on the server already, don't save it again.
    React.useEffect(() => onValueFromProfileTab((key, value) => {
        if (!synced.current || !value || typeof value !== "object") return
        if (key === VC_SETTINGS_KEY) synced.current = snapshotWithReceived(synced.current, "videoCore", value, vc_initialSettings)
        else if (key === MEDIA_CORE_PREFERENCES_KEY) synced.current = snapshotWithReceived(synced.current, "mediaCore", value, vc_initialSettings)
    }), [])

    React.useEffect(() => {
        if (!synced.current) return
        const v = JSON.stringify(withoutSharedVideoCore(videoCore))
        const m = JSON.stringify(withoutSharedMediaCore(mediaCore))
        const shared = localSharedPrefs({ ...vc_initialSettings, ...videoCore }, mediaCore, typeof timeZone === "string" ? timeZone : "")
        const sharedChanges = changedSharedPrefs(synced.current.shared, shared)
        if (v === synced.current.videoCore && m === synced.current.mediaCore && !sharedChanges) return
        const timer = setTimeout(() => {
            if (!synced.current) return
            const web: { videoCore?: unknown, mediaCore?: unknown } = {}
            if (v !== synced.current.videoCore) web.videoCore = JSON.parse(v)
            if (m !== synced.current.mediaCore) web.mediaCore = JSON.parse(m)
            const patch: { shared?: SharedPrefs, web?: typeof web } = {}
            if (web.videoCore || web.mediaCore) patch.web = web
            if (sharedChanges) patch.shared = sharedChanges
            synced.current = { videoCore: v, mediaCore: m, shared }
            void patchMyPlayerPrefsRequest(patch as any, password).catch(() => undefined)
        }, SAVE_DELAY_MS)
        return () => clearTimeout(timer)
    }, [videoCore, mediaCore, timeZone, password])

    return null
}
