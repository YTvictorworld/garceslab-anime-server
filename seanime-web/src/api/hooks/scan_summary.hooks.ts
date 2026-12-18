import { useServerQuery } from "@/api/client/requests"
import { API_ENDPOINTS } from "@/api/generated/endpoints"
import { Summary_ScanSummaryItem } from "@/api/generated/types"

export function useGetScanSummaries() {
    return useServerQuery<Array<Summary_ScanSummaryItem>>({
        endpoint: API_ENDPOINTS.SCAN_SUMMARY.GetScanSummaries.endpoint,
        method: API_ENDPOINTS.SCAN_SUMMARY.GetScanSummaries.methods[0],
        queryKey: [API_ENDPOINTS.SCAN_SUMMARY.GetScanSummaries.key],
        // Garceslab Anime: the local library scanner is parked (S-16b); its route answers 501.
        enabled: false,
    })
}

