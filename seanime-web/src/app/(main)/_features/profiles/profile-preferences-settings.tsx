// Garceslab Anime (#101): Settings → Preferences, the tab's profile's own viewer preferences.

import { buildSeaQuery, getProfileErrorMessage, getSeaErrorCode } from "@/api/client/requests"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { Models_Theme } from "@/api/generated/types"
import { getMyPlayerPrefsRequest, patchMyPlayerPrefsRequest, patchMyProfileSettingsRequest } from "@/api/hooks/profiles.hooks"
import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { buildPreferencesPatch, preferencesFromStatus, RESOLUTION_OPTIONS, ViewerPreferences } from "@/app/(main)/_features/profiles/profile-preferences"
import { useServerStatus } from "@/app/(main)/_hooks/use-server-status"
import { SettingsCard } from "@/app/(main)/settings/_components/settings-card"
import { Button } from "@/components/ui/button"
import { Select } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { useQueryClient } from "@tanstack/react-query"
import { useAtomValue } from "jotai"
import React from "react"
import { toast } from "sonner"

type SpoilerKey = "hideAnimeSpoilers" | "hideAnimeSpoilerThumbnails" | "hideAnimeSpoilerTitles" | "hideAnimeSpoilerDescriptions"

const SPOILERS: { key: SpoilerKey, label: string }[] = [
    { key: "hideAnimeSpoilers", label: "Hide spoilers of episodes you haven't watched" },
    { key: "hideAnimeSpoilerThumbnails", label: "Blur their thumbnails" },
    { key: "hideAnimeSpoilerTitles", label: "Hide their titles" },
    { key: "hideAnimeSpoilerDescriptions", label: "Hide their descriptions" },
]

/** Your viewer preferences: they only change for your profile, never for the others. */
export function PreferencesSettings() {
    const status = useServerStatus()
    const password = useAtomValue(serverAuthTokenAtom)
    const qc = useQueryClient()

    const saved = React.useMemo(
        () => preferencesFromStatus(status?.settings, status?.debridSettings, status?.torrentstreamSettings),
        [status?.settings, status?.debridSettings, status?.torrentstreamSettings],
    )
    const [prefs, setPrefs] = React.useState<ViewerPreferences>(saved)
    React.useEffect(() => setPrefs(saved), [saved])

    const theme = status?.themeSettings
    const savedSpoilers = React.useMemo(() => ({
        hideAnimeSpoilers: !!theme?.hideAnimeSpoilers,
        hideAnimeSpoilerThumbnails: !!theme?.hideAnimeSpoilerThumbnails,
        hideAnimeSpoilerTitles: !!theme?.hideAnimeSpoilerTitles,
        hideAnimeSpoilerDescriptions: !!theme?.hideAnimeSpoilerDescriptions,
    }), [theme])
    const [spoilers, setSpoilers] = React.useState(savedSpoilers)
    React.useEffect(() => setSpoilers(savedSpoilers), [savedSpoilers])

    // Automatic subtitle translation (shared with the TV; the server's default is on).
    const [autoTranslate, setAutoTranslate] = React.useState<boolean | null>(null)
    const [savedAutoTranslate, setSavedAutoTranslate] = React.useState<boolean | null>(null)
    React.useEffect(() => {
        let cancelled = false
        getMyPlayerPrefsRequest(password).then(p => {
            if (cancelled) return
            const v = p?.shared?.autoTranslateSubtitles ?? true
            setAutoTranslate(v)
            setSavedAutoTranslate(v)
        }).catch(() => {
        })
        return () => {
            cancelled = true
        }
    }, [password])

    const [busy, setBusy] = React.useState(false)
    const patch = buildPreferencesPatch(saved, prefs)
    const spoilersChanged = SPOILERS.some(s => spoilers[s.key] !== savedSpoilers[s.key])
    const translateChanged = autoTranslate !== null && autoTranslate !== savedAutoTranslate
    const dirty = !!patch || spoilersChanged || translateChanged

    const set = <K extends keyof ViewerPreferences>(k: K) => (v: ViewerPreferences[K]) => setPrefs(p => ({ ...p, [k]: v }))

    async function save() {
        setBusy(true)
        try {
            if (patch) await patchMyProfileSettingsRequest(patch, password)
            if (spoilersChanged && theme) {
                // The theme is per profile already: the spoiler options go with it.
                await buildSeaQuery<Models_Theme>({
                    endpoint: API_ENDPOINTS.THEME.UpdateTheme.endpoint,
                    method: "PATCH",
                    data: { theme: { ...theme, ...spoilers } },
                    password,
                })
            }
            if (translateChanged) {
                await patchMyPlayerPrefsRequest({ shared: { autoTranslateSubtitles: autoTranslate! } }, password)
                setSavedAutoTranslate(autoTranslate)
            }
            await qc.invalidateQueries({ queryKey: [API_ENDPOINTS.STATUS.GetStatus.key] })
            toast.success("Preferences saved")
        }
        catch (err) {
            toast.error(getProfileErrorMessage(getSeaErrorCode(err)) || "Your preferences couldn't be saved")
        }
        finally {
            setBusy(false)
        }
    }

    if (!status?.currentProfile) {
        return <p className="text-sm text-[--muted]">Choose a profile first.</p>
    }

    return (
        <div data-profile-preferences className="space-y-4">
            <SettingsCard>
                <p className="text-sm text-[--muted]">
                    These are your own preferences: changing them here only changes them for your profile, on every device.
                </p>
            </SettingsCard>

            <SettingsCard title="Episodes">
                <Switch side="right" label="Update my progress when I finish an episode" value={prefs.autoUpdateProgress}
                        onValueChange={set("autoUpdateProgress")} />
                <Switch side="right" label="Play the next episode automatically" value={prefs.autoPlayNextEpisode}
                        onValueChange={set("autoPlayNextEpisode")} />
                <Switch side="right" label="Continue where I left off" value={prefs.enableWatchContinuity}
                        onValueChange={set("enableWatchContinuity")} />
            </SettingsCard>

            <SettingsCard title="Anime display">
                {SPOILERS.map(s => (
                    <Switch key={s.key} side="right" label={s.label} value={spoilers[s.key]}
                            disabled={s.key !== "hideAnimeSpoilers" && !spoilers.hideAnimeSpoilers}
                            onValueChange={v => setSpoilers(p => ({ ...p, [s.key]: v }))} />
                ))}
                <Switch side="right" label="Don't play trailers on anime cards" value={prefs.disableAnimeCardTrailers}
                        onValueChange={set("disableAnimeCardTrailers")} />
                <Switch side="right" label="Hide the audience score" value={prefs.hideAudienceScore}
                        onValueChange={set("hideAudienceScore")} />
                <Switch side="right" label="Show adult content" value={prefs.enableAdultContent}
                        onValueChange={set("enableAdultContent")} />
                <Switch side="right" label="Blur adult content" value={prefs.blurAdultContent} disabled={!prefs.enableAdultContent}
                        onValueChange={set("blurAdultContent")} />
            </SettingsCard>

            <SettingsCard title="Streaming">
                <Switch side="right" label="Show whether episodes are available" value={prefs.showTorrentAvailability}
                        onValueChange={set("showTorrentAvailability")} />
                <p className="font-semibold text-sm pt-2">Debrid streaming</p>
                <Switch side="right" label="Choose the release automatically" value={prefs.debridAutoSelect}
                        onValueChange={set("debridAutoSelect")} data-pref-debrid-autoselect />
                <Select label="Preferred resolution" options={RESOLUTION_OPTIONS} value={prefs.debridResolution}
                        onValueChange={set("debridResolution")} data-pref-debrid-resolution />
                <Switch side="right" label="Show debrid streams in my library" value={prefs.debridIncludeInLibrary}
                        onValueChange={set("debridIncludeInLibrary")} />
                <p className="font-semibold text-sm pt-2">Torrent streaming</p>
                <Switch side="right" label="Choose the release automatically" value={prefs.torrentAutoSelect}
                        onValueChange={set("torrentAutoSelect")} />
                <Select label="Preferred resolution" options={RESOLUTION_OPTIONS} value={prefs.torrentResolution}
                        onValueChange={set("torrentResolution")} />
                <Switch side="right" label="Show torrent streams in my library" value={prefs.torrentIncludeInLibrary}
                        onValueChange={set("torrentIncludeInLibrary")} />
            </SettingsCard>

            <SettingsCard title="Subtitles">
                <Switch side="right" label="Translate subtitles automatically when there are none in Spanish"
                        value={autoTranslate ?? true} disabled={autoTranslate === null}
                        onValueChange={setAutoTranslate} />
            </SettingsCard>

            <div className="flex justify-end">
                <Button intent="primary" disabled={!dirty} loading={busy} onClick={save} data-save-preferences>Save</Button>
            </div>
        </div>
    )
}
