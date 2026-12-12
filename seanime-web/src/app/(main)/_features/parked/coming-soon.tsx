// Garceslab Anime: features that are parked on the server (internal/parked, refactor step S-16a)
// stay visible in the web but disabled, with a "Coming soon" tooltip, instead of failing with an
// error when used. See docs/architecture/overview.md, "Parking a feature".
import { Tooltip } from "@/components/ui/tooltip"
import { cn } from "@/components/ui/core/styling"
import React from "react"

/** The tooltip text of a parked feature. */
export const COMING_SOON = "Coming soon"

/**
 * Wraps a disabled control of a parked feature so it shows "Coming soon" on hover. A disabled
 * button doesn't receive pointer events, so the tooltip sits on a wrapper.
 */
export function ComingSoon(props: { children: React.ReactNode, label?: string, className?: string }) {
    const { children, label, className } = props
    return (
        <Tooltip
            trigger={<span data-coming-soon className={cn("inline-flex cursor-not-allowed", className)}>{children}</span>}
        >
            {label ? `${label}: ${COMING_SOON.toLowerCase()}` : COMING_SOON}
        </Tooltip>
    )
}
