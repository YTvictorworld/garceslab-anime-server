import { useSeaQuery, useServerQuery } from "@/api/client/requests"
import { PatchPlaybackSession_Variables } from "@/api/generated/endpoint.types"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { Playback_ConversionStatus, Playback_OCRTrack, Playback_PlaybackNetwork, Playback_PlaybackSession } from "@/api/generated/types"
import axios from "axios"
import React from "react"

const E = API_ENDPOINTS.PLAYBACK_SESSIONS

/**
 * Garceslab Anime (#100): the browser player's requests about its playback session (the decision,
 * a change of quality or audio track, the server's conversion status). Called from the player's
 * own timers and menu, not as queries.
 */
export function usePlaybackSessionRequests() {
    const { seaFetch } = useSeaQuery()
    return React.useMemo(() => ({
        get: (id: string) => seaFetch<Playback_PlaybackSession>(E.GetPlaybackSession.endpoint.replace("{id}", encodeURIComponent(id)), "GET"),
        patch: (id: string, body: PatchPlaybackSession_Variables) =>
            seaFetch<Playback_PlaybackSession, PatchPlaybackSession_Variables>(E.PatchPlaybackSession.endpoint.replace("{id}", encodeURIComponent(id)),
                "PATCH", body),
        conversionStatus: () => seaFetch<Playback_ConversionStatus>(E.GetConversionStatus.endpoint, "GET"),
        // Where the server sees this device (direct play has no session telling it).
        network: () => seaFetch<Playback_PlaybackNetwork>(E.GetPlaybackNetwork.endpoint, "GET"),
        // Any request counts for this device's viewer session: the cheapest read, kept alive by
        // the open player (a paused video makes no request).
        touch: () => seaFetch<unknown>(API_ENDPOINTS.PROFILES_VIEWERS.GetViewerSessions.endpoint, "GET"),
        // The OCR tracks of the caller's playback (its session's file, else its direct play's), with their text.
        ocrTracks: (sessionId?: string) => seaFetch<Playback_OCRTrack[]>(API_ENDPOINTS.PLAYBACK_OCR.GetOCRTracks.endpoint, "GET",
            undefined, sessionId ? { session: sessionId, content: "1" } : { content: "1" }),
    }), [seaFetch])
}

/** The server's message for a failed request (plain words: the playback errors are written for people). */
export function playbackRequestErrorText(error: unknown): string {
    if (axios.isAxiosError(error)) {
        const data = error.response?.data as { error?: unknown } | undefined
        if (typeof data?.error === "string" && data.error.trim()) return data.error.trim()
    }
    return error instanceof Error ? error.message : ""
}

/** The server's video conversion self-check, limit and temperatures, for the admin settings. */
export function useGetConversionStatus(enabled = true) {
    return useServerQuery<Playback_ConversionStatus>({
        endpoint: E.GetConversionStatus.endpoint,
        method: E.GetConversionStatus.methods[0],
        queryKey: [E.GetConversionStatus.key],
        enabled,
        refetchInterval: 15_000,
        muteError: true,
    })
}
