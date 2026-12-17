import { ComingSoon } from "@/app/(main)/_features/parked/coming-soon"
import { DropdownMenuItem } from "@/components/ui/dropdown-menu"
import React from "react"
import { LiaRandomSolid } from "react-icons/lia"

type PlayRandomEpisodeButtonProps = {
    children?: React.ReactNode
}

// Garceslab Anime: playing a random episode opened it in the desktop media player, which is parked
// (S-16c, #143): the entry stays, disabled, with "Coming soon".
export function PlayRandomEpisodeButton(props: PlayRandomEpisodeButtonProps) {

    const {
        children,
        ...rest
    } = props

    return (
        <>
            <ComingSoon label="Play random anime" className="w-full">
                <DropdownMenuItem disabled>
                    <LiaRandomSolid className="text-2xl" />
                    <span>Play random anime</span>
                </DropdownMenuItem>
            </ComingSoon>
        </>
    )
}
