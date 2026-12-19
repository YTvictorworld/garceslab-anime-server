import { Models_MediaPlayerSettings, Models_NakamaSettings, Models_TorrentSettings } from "@/api/generated/types"

/**
 * The settings' passwords and API keys stay on the server (#288): the server never sends them back,
 * only whether each one is configured. A form starts with an empty field and a "remove" flag per
 * secret; saving sends an empty value to keep the stored one, a new value to replace it, or the
 * clear flag to remove it.
 */
export type SettingsSecretsFormValues = {
    vlcPassword?: string
    clearVlcPassword?: boolean
    vcTranslateApiKey?: string
    clearVcTranslateApiKey?: boolean
    qbittorrentPassword?: string
    clearQbittorrentPassword?: boolean
    transmissionPassword?: string
    clearTransmissionPassword?: boolean
    nakamaHostPassword?: string
    clearNakamaHostPassword?: boolean
    nakamaRemoteServerPassword?: string
    clearNakamaRemoteServerPassword?: boolean
}

/** What one secret field sends: a typed value wins over "remove". */
export function secretSettingPayload(value: string | undefined, clear: boolean | undefined): { value: string, clear: boolean } {
    const v = value ?? ""
    return { value: v, clear: !v && !!clear }
}

/** The empty secret fields and flags a settings form starts with (and goes back to after a save). */
export const EMPTY_SETTINGS_SECRETS_FORM_VALUES: Required<SettingsSecretsFormValues> = {
    vlcPassword: "",
    clearVlcPassword: false,
    vcTranslateApiKey: "",
    clearVcTranslateApiKey: false,
    qbittorrentPassword: "",
    clearQbittorrentPassword: false,
    transmissionPassword: "",
    clearTransmissionPassword: false,
    nakamaHostPassword: "",
    clearNakamaHostPassword: false,
    nakamaRemoteServerPassword: "",
    clearNakamaRemoteServerPassword: false,
}

/**
 * The media player secrets to save. current is the section the server sent (for the ...Configured
 * flags, which the server recomputes anyway).
 */
export function mediaPlayerSecretsPayload(data: SettingsSecretsFormValues, current?: Partial<Models_MediaPlayerSettings> | null): Pick<Models_MediaPlayerSettings,
    "vlcPassword" | "vlcPasswordConfigured" | "clearVlcPassword" | "vcTranslateApiKey" | "vcTranslateApiKeyConfigured" | "clearVcTranslateApiKey"> {
    const vlc = secretSettingPayload(data.vlcPassword, data.clearVlcPassword)
    const translate = secretSettingPayload(data.vcTranslateApiKey?.trim(), data.clearVcTranslateApiKey)
    return {
        vlcPassword: vlc.value,
        vlcPasswordConfigured: !!current?.vlcPasswordConfigured,
        clearVlcPassword: vlc.clear,
        vcTranslateApiKey: translate.value,
        vcTranslateApiKeyConfigured: !!current?.vcTranslateApiKeyConfigured,
        clearVcTranslateApiKey: translate.clear,
    }
}

export function torrentSecretsPayload(data: SettingsSecretsFormValues, current?: Partial<Models_TorrentSettings> | null): Pick<Models_TorrentSettings,
    "qbittorrentPassword" | "qbittorrentPasswordConfigured" | "clearQbittorrentPassword" | "transmissionPassword" | "transmissionPasswordConfigured" | "clearTransmissionPassword"> {
    const qbit = secretSettingPayload(data.qbittorrentPassword, data.clearQbittorrentPassword)
    const transmission = secretSettingPayload(data.transmissionPassword, data.clearTransmissionPassword)
    return {
        qbittorrentPassword: qbit.value,
        qbittorrentPasswordConfigured: !!current?.qbittorrentPasswordConfigured,
        clearQbittorrentPassword: qbit.clear,
        transmissionPassword: transmission.value,
        transmissionPasswordConfigured: !!current?.transmissionPasswordConfigured,
        clearTransmissionPassword: transmission.clear,
    }
}

export function nakamaSecretsPayload(data: SettingsSecretsFormValues, current?: Partial<Models_NakamaSettings> | null): Pick<Models_NakamaSettings,
    "hostPassword" | "hostPasswordConfigured" | "clearHostPassword" | "remoteServerPassword" | "remoteServerPasswordConfigured" | "clearRemoteServerPassword"> {
    const host = secretSettingPayload(data.nakamaHostPassword, data.clearNakamaHostPassword)
    const remote = secretSettingPayload(data.nakamaRemoteServerPassword, data.clearNakamaRemoteServerPassword)
    return {
        hostPassword: host.value,
        hostPasswordConfigured: !!current?.hostPasswordConfigured,
        clearHostPassword: host.clear,
        remoteServerPassword: remote.value,
        remoteServerPasswordConfigured: !!current?.remoteServerPasswordConfigured,
        clearRemoteServerPassword: remote.clear,
    }
}
