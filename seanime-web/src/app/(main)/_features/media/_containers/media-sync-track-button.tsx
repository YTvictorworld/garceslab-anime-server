// Garceslab Anime: offline mode is parked on the server (internal/parked/offline, S-16a). The
// "save locally" button stays visible but disabled, with a "Coming soon" tooltip, and doesn't ask
// the server whether the media is tracked (that route answers 501). The old button is under the
// git tag before-parking.
import { ComingSoon } from "@/app/(main)/_features/parked/coming-soon"
import { IconButton } from "@/components/ui/button"
import React from "react"
import { MdOutlineDownloadForOffline } from "react-icons/md"

type MediaSyncTrackButtonProps = {
    mediaId: number
    type: "anime" | "manga"
    size?: "sm" | "md" | "lg"
}

export function MediaSyncTrackButton(props: MediaSyncTrackButtonProps) {

    const {
        mediaId,
        type,
        size,
        ...rest
    } = props

    return (
        <ComingSoon label="Save locally">
            <IconButton
                icon={<MdOutlineDownloadForOffline />}
                intent="gray-subtle"
                size={size}
                disabled
                {...rest}
            />
        </ComingSoon>
    )
}
