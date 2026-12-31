// Garceslab Anime (#101): Settings → My profile. The tab's profile changes its own name, avatar
// and PIN; the PIN change asks for the current PIN. A forgotten PIN is reset by the server's
// owner (for now in Settings → Profiles, later in the admin panel).

import { getProfileErrorMessage, getSeaErrorCode } from "@/api/client/requests"
import { selectProfileRequest, setMyPinRequest, useUpdateProfile } from "@/api/hooks/profiles.hooks"
import { serverAuthTokenAtom } from "@/app/(main)/_atoms/server-status.atoms"
import { useCurrentProfile } from "@/app/(main)/_features/profiles/profile-menu"
import { PinFields, ProfileIdentityFields } from "@/app/(main)/_features/profiles/profile-form"
import { checkPinChange } from "@/app/(main)/_features/profiles/profile-preferences"
import { useProfileSwitcher } from "@/app/(main)/_features/profiles/use-profile-switcher"
import { SettingsCard } from "@/app/(main)/settings/_components/settings-card"
import { Button } from "@/components/ui/button"
import { TextInput } from "@/components/ui/text-input"
import { useAtomValue } from "jotai"
import React from "react"
import { toast } from "sonner"

export function MyProfileSettings() {
    const profile = useCurrentProfile()
    if (!profile) return <p className="text-sm text-[--muted]">Choose a profile first.</p>
    return (
        <div data-my-profile className="space-y-4">
            <MyIdentity key={`${profile.id}-${profile.updatedAt}`} />
            <MyPin key={`pin-${profile.id}-${profile.hasPin}`} />
        </div>
    )
}

function MyIdentity() {
    const profile = useCurrentProfile()!
    const { mutate: update, isPending } = useUpdateProfile(profile.id)
    const [name, setName] = React.useState(profile.name)
    const [avatarId, setAvatarId] = React.useState(profile.avatarId)
    const [color, setColor] = React.useState(profile.color ?? "")
    const dirty = name.trim() !== profile.name || avatarId !== profile.avatarId || color !== (profile.color ?? "")

    return (
        <SettingsCard title="Name and avatar">
            <ProfileIdentityFields
                name={name}
                onNameChange={setName}
                avatarId={avatarId}
                onAvatarChange={a => setAvatarId(a.id)}
                color={color}
                onColorChange={setColor}
            />
            <div className="flex justify-end">
                <Button intent="primary" disabled={!dirty || !name.trim()} loading={isPending}
                        onClick={() => update({ name: name.trim(), avatarId, color })} data-save-my-profile>Save</Button>
            </div>
        </SettingsCard>
    )
}

export function MyPin() {
    const profile = useCurrentProfile()!
    const password = useAtomValue(serverAuthTokenAtom)
    const { enter } = useProfileSwitcher()
    const [currentPin, setCurrentPin] = React.useState("")
    const [pin, setPin] = React.useState("")
    const [confirm, setConfirm] = React.useState("")
    const [busy, setBusy] = React.useState(false)
    const [error, setError] = React.useState<string | undefined>()

    async function apply(remove: boolean) {
        const check = checkPinChange({ hasPin: profile.hasPin, currentPin, pin, confirm, remove })
        if (!check.ok) {
            setError(check.error)
            return
        }
        setError(undefined)
        setBusy(true)
        try {
            await setMyPinRequest(profile.id, check.body, password)
        }
        catch (err) {
            setBusy(false)
            setError(getProfileErrorMessage(getSeaErrorCode(err)) || "The PIN couldn't be changed")
            return
        }
        toast.success(check.body.pin ? "PIN saved" : "PIN removed")
        // A PIN change closes the profile's sessions, this one included: enter again.
        try {
            const session = await selectProfileRequest(profile.id, password, check.body.pin ?? undefined)
            if (session) await enter({ profileToken: session.profileToken, expiresAt: session.expiresAt, profileId: profile.id })
        }
        catch {
        }
        setBusy(false)
    }

    return (
        <SettingsCard
            title="PIN"
            description={profile.hasPin
                ? "Change or remove your PIN. If you forgot it, ask the server's owner to reset it."
                : "Set a PIN so nobody enters your profile by mistake."}
        >
            <div className="space-y-3" data-my-pin>
                {profile.hasPin && <TextInput
                    label="Current PIN"
                    type="password"
                    inputMode="numeric"
                    autoComplete="off"
                    value={currentPin}
                    onValueChange={v => setCurrentPin(v.replace(/\D/g, "").slice(0, 6))}
                    data-my-current-pin
                />}
                <PinFields pin={pin} confirm={confirm} onPinChange={setPin} onConfirmChange={setConfirm} />
                {error && <p className="text-sm text-[--red]" data-my-pin-error>{error}</p>}
                <div className="flex flex-wrap justify-end gap-2">
                    {profile.hasPin && <Button intent="alert-subtle" loading={busy} onClick={() => apply(true)}>Remove PIN</Button>}
                    <Button intent="primary" loading={busy} onClick={() => apply(false)} data-save-my-pin>
                        {profile.hasPin ? "Change PIN" : "Set PIN"}
                    </Button>
                </div>
            </div>
        </SettingsCard>
    )
}
