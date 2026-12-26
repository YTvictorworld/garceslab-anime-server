// Garceslab Anime (#100): this browser's capability profile for a debrid stream start (the real
// navigator, video element and hls.js; the logic is in client-profile.ts).

import type { DebridClient_ClientProfileBody } from "@/api/generated/types"
import { isChromiumBased } from "@/lib/utils/browser-detection"
import Hls from "hls.js"
import { currentBrowserMediaEnv } from "./browser-playback"
import { clientProfileFor, loadBandwidthKbps, type ProfileMediaEnv } from "./client-profile"
import { chosenQualities, type NetworkClass, type PlaybackQuality } from "./playback-quality"

function storage(): Storage | null {
    try {
        return typeof window !== "undefined" ? window.localStorage : null
    }
    catch {
        return null
    }
}

function currentProfileEnv(): ProfileMediaEnv {
    const env = currentBrowserMediaEnv(isChromiumBased())
    const mc = typeof navigator !== "undefined" ? navigator.mediaCapabilities : undefined
    let mseHls = false
    try {
        mseHls = Hls.isSupported()
    }
    catch {
        mseHls = false
    }
    return {
        canPlayType: env.canPlayType,
        decodingInfo: mc?.decodingInfo ? (config => mc.decodingInfo(config)) : undefined,
        isChromium: env.isChromium,
        canSwitchAudioTracks: env.canSwitchAudioTracks,
        mseHls,
        bandwidthKbps: loadBandwidthKbps(storage()),
    }
}

/**
 * What a "browser" start sends: the capability profile, and the qualities the person picked at
 * home and away, if any (the server uses the one for where the device is now).
 */
export async function browserStartOptions(): Promise<{
    clientProfile: DebridClient_ClientProfileBody,
    qualityByNetwork?: Partial<Record<NetworkClass, PlaybackQuality>>
}> {
    const clientProfile = await clientProfileFor(currentProfileEnv(), storage(), Date.now())
    const picks = chosenQualities(storage())
    return Object.keys(picks).length ? { clientProfile, qualityByNetwork: picks } : { clientProfile }
}
