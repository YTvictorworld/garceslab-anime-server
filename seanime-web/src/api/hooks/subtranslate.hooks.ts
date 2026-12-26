import { useServerMutation, useServerQuery } from "@/api/client/requests"
import { getServerBaseUrl } from "@/api/client/server-url"
import {
    ListSubtitleTranslationAiring_Variables,
    ListSubtitleTranslationJobs_Variables,
    RetrySubtitleTranslationJob_Variables,
    SaveSubtitleTranslationGlossary_Variables,
} from "@/api/generated/endpoint.types"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import {
    SubTranslate_AiringEntry,
    SubTranslate_GlossaryEntry,
    SubTranslate_Job,
    SubTranslate_JobStatus,
    SubTranslate_ServiceInfo,
    SubTranslate_Settings,
    SubTranslate_TestResult,
} from "@/api/generated/types"
import { getClientId, getClientIdProof } from "@/lib/server/client-id"
import { getProfileToken } from "@/lib/server/profile-session"
import { SubTranslateSettingsPatch } from "@/lib/subtranslate/subtranslate"
import { useQueryClient } from "@tanstack/react-query"
import axios from "axios"
import { toast } from "sonner"

/**
 * Garceslab Anime: subtitle translation on the server (Settings → Translation). The API key is
 * never returned, only apiKeyConfigured.
 */
const E = API_ENDPOINTS.SUBTRANSLATE

function useInvalidateJobs() {
    const qc = useQueryClient()
    return async () => {
        await qc.invalidateQueries({ queryKey: [E.ListSubtitleTranslationJobs.key] })
        await qc.invalidateQueries({ queryKey: [E.GetSubtitleTranslationInfo.key] })
    }
}

export function useGetSubtitleTranslationSettings() {
    return useServerQuery<SubTranslate_Settings>({
        endpoint: E.GetSubtitleTranslationSettings.endpoint,
        method: E.GetSubtitleTranslationSettings.methods[0],
        queryKey: [E.GetSubtitleTranslationSettings.key],
    })
}

export function useSaveSubtitleTranslationSettings() {
    const qc = useQueryClient()
    return useServerMutation<SubTranslate_Settings, SubTranslateSettingsPatch>({
        endpoint: E.SaveSubtitleTranslationSettings.endpoint,
        method: E.SaveSubtitleTranslationSettings.methods[0],
        mutationKey: [E.SaveSubtitleTranslationSettings.key],
        onSuccess: async data => {
            if (data) qc.setQueryData([E.GetSubtitleTranslationSettings.key], data)
            await qc.invalidateQueries({ queryKey: [E.GetSubtitleTranslationSettings.key] })
            await qc.invalidateQueries({ queryKey: [E.GetSubtitleTranslationInfo.key] })
            toast.success("Translation settings saved")
        },
    })
}

/** The service's live state. Polls every 10 s while the tab is open (enabled). */
export function useGetSubtitleTranslationInfo(enabled = true) {
    return useServerQuery<SubTranslate_ServiceInfo>({
        endpoint: E.GetSubtitleTranslationInfo.endpoint,
        method: E.GetSubtitleTranslationInfo.methods[0],
        queryKey: [E.GetSubtitleTranslationInfo.key],
        enabled,
        muteError: true,
        refetchInterval: enabled ? 10_000 : false,
    })
}

/** "Test connection": checks the server and translates one sample line (may take a while). */
export function useTestSubtitleTranslationServer() {
    const qc = useQueryClient()
    return useServerMutation<SubTranslate_TestResult>({
        endpoint: E.TestSubtitleTranslationServer.endpoint,
        method: E.TestSubtitleTranslationServer.methods[0],
        mutationKey: [E.TestSubtitleTranslationServer.key],
        onSuccess: async () => {
            await qc.invalidateQueries({ queryKey: [E.GetSubtitleTranslationInfo.key] })
        },
    })
}

export function useListSubtitleTranslationJobs(vars: ListSubtitleTranslationJobs_Variables, enabled = true) {
    return useServerQuery<Array<SubTranslate_Job>, ListSubtitleTranslationJobs_Variables>({
        endpoint: E.ListSubtitleTranslationJobs.endpoint,
        method: E.ListSubtitleTranslationJobs.methods[0],
        params: vars,
        queryKey: [E.ListSubtitleTranslationJobs.key, vars.status ?? "", vars.mediaId ?? 0],
        enabled,
        // While something runs, the progress bars move.
        refetchInterval: query => (query.state.data?.some(j => j.status === "translating" || j.status === "extracting" || j.status === "queued")
            ? 5_000
            : 30_000),
    })
}

export function useRetrySubtitleTranslationJob(id: string) {
    const invalidate = useInvalidateJobs()
    return useServerMutation<SubTranslate_JobStatus, RetrySubtitleTranslationJob_Variables>({
        endpoint: E.RetrySubtitleTranslationJob.endpoint.replace("{id}", encodeURIComponent(id)),
        method: E.RetrySubtitleTranslationJob.methods[0],
        mutationKey: [E.RetrySubtitleTranslationJob.key, id],
        onSuccess: async () => {
            await invalidate()
            toast.success("Translating again")
        },
    })
}

export function useCancelSubtitleTranslationJob(id: string) {
    const invalidate = useInvalidateJobs()
    return useServerMutation<boolean>({
        endpoint: E.CancelSubtitleTranslationJob.endpoint.replace("{id}", encodeURIComponent(id)),
        method: E.CancelSubtitleTranslationJob.methods[0],
        mutationKey: [E.CancelSubtitleTranslationJob.key, id],
        onSuccess: async () => {
            await invalidate()
            toast.success("Translation stopped")
        },
    })
}

export function useDeleteSubtitleTranslationJob(id: string) {
    const invalidate = useInvalidateJobs()
    return useServerMutation<boolean>({
        endpoint: E.DeleteSubtitleTranslationJob.endpoint.replace("{id}", encodeURIComponent(id)),
        method: E.DeleteSubtitleTranslationJob.methods[0],
        mutationKey: [E.DeleteSubtitleTranslationJob.key, id],
        onSuccess: async () => {
            await invalidate()
            toast.success("Translation deleted")
        },
    })
}

/** The address of a translation's subtitle file (.ass or .srt). */
export function subtitleTranslationFileUrl(id: string): string {
    return getServerBaseUrl() + E.GetSubtitleTranslationFile.endpoint.replace("{id}", encodeURIComponent(id))
}

/**
 * Downloads a translation's subtitle file. The route needs the profile (and the server password if
 * there is one), so it is fetched with the same headers as the API calls, then saved.
 */
export async function downloadSubtitleTranslationFile(id: string, password?: string): Promise<void> {
    const headers: Record<string, string> = {}
    if (password) headers["X-Seanime-Token"] = password
    const profileToken = getProfileToken()
    if (profileToken) headers["X-Seanime-Profile"] = profileToken
    const clientId = getClientId()
    if (clientId) headers["X-Seanime-Client-Id"] = clientId
    const proof = getClientIdProof()
    if (proof) headers["X-Seanime-Client-Id-Proof"] = proof

    const res = await axios.get<Blob>(subtitleTranslationFileUrl(id), { headers, responseType: "blob", withCredentials: true })
    const disposition = String(res.headers["content-disposition"] ?? "")
    const match = /filename\*?=(?:UTF-8'')?"?([^";]+)"?/i.exec(disposition)
    const name = match ? decodeURIComponent(match[1]) : `translation-${id}.ass`
    const url = URL.createObjectURL(res.data)
    const a = document.createElement("a")
    a.href = url
    a.download = name
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function useGetSubtitleTranslationGlossary(mediaId: number | null) {
    return useServerQuery<Array<SubTranslate_GlossaryEntry>>({
        endpoint: E.GetSubtitleTranslationGlossary.endpoint.replace("{mediaId}", String(mediaId ?? 0)),
        method: E.GetSubtitleTranslationGlossary.methods[0],
        queryKey: [E.GetSubtitleTranslationGlossary.key, mediaId],
        enabled: mediaId !== null && mediaId >= 0,
    })
}

export function useSaveSubtitleTranslationGlossary(mediaId: number) {
    const qc = useQueryClient()
    return useServerMutation<Array<SubTranslate_GlossaryEntry>, SaveSubtitleTranslationGlossary_Variables>({
        endpoint: E.SaveSubtitleTranslationGlossary.endpoint.replace("{mediaId}", String(mediaId)),
        method: E.SaveSubtitleTranslationGlossary.methods[0],
        mutationKey: [E.SaveSubtitleTranslationGlossary.key, mediaId],
        onSuccess: async data => {
            if (data) qc.setQueryData([E.GetSubtitleTranslationGlossary.key, mediaId], data)
            toast.success("Glossary saved")
        },
    })
}

export function useListSubtitleTranslationAiring(vars: ListSubtitleTranslationAiring_Variables, enabled = true) {
    return useServerQuery<Array<SubTranslate_AiringEntry>, ListSubtitleTranslationAiring_Variables>({
        endpoint: E.ListSubtitleTranslationAiring.endpoint,
        method: E.ListSubtitleTranslationAiring.methods[0],
        params: vars,
        queryKey: [E.ListSubtitleTranslationAiring.key, !!vars.all],
        enabled,
        refetchInterval: 60_000,
    })
}

export function useCheckSubtitleTranslationAiring(id: number) {
    const qc = useQueryClient()
    return useServerMutation<SubTranslate_AiringEntry>({
        endpoint: E.CheckSubtitleTranslationAiring.endpoint.replace("{id}", String(id)),
        method: E.CheckSubtitleTranslationAiring.methods[0],
        mutationKey: [E.CheckSubtitleTranslationAiring.key, id],
        onSuccess: async () => {
            await qc.invalidateQueries({ queryKey: [E.ListSubtitleTranslationAiring.key] })
            await qc.invalidateQueries({ queryKey: [E.ListSubtitleTranslationJobs.key] })
        },
    })
}

export function useCancelSubtitleTranslationAiring(id: number) {
    const qc = useQueryClient()
    return useServerMutation<boolean>({
        endpoint: E.CancelSubtitleTranslationAiring.endpoint.replace("{id}", String(id)),
        method: E.CancelSubtitleTranslationAiring.methods[0],
        mutationKey: [E.CancelSubtitleTranslationAiring.key, id],
        onSuccess: async () => {
            await qc.invalidateQueries({ queryKey: [E.ListSubtitleTranslationAiring.key] })
            toast.success("Stopped waiting for this episode")
        },
    })
}
