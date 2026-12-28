import { Button } from "@/components/ui/button"
import { Modal } from "@/components/ui/modal"
import React from "react"
import { IoSadOutline } from "react-icons/io5"
import { EPISODE_NOT_FOUND_TEXT, episodeNotFoundCard } from "./episode-not-found"

/**
 * Garceslab Anime: the card shown when the episode has no release (episode-not-found.ts), mounted
 * once in the main layout. OK (and Escape, or a click outside) closes it; "Try again" runs the same
 * start again. The web's version of the TV app's episode not found card.
 */
export function EpisodeNotFoundCard() {
    const state = React.useSyncExternalStore(episodeNotFoundCard.subscribe, episodeNotFoundCard.state, episodeNotFoundCard.state)

    return (
        <Modal
            open={state.open}
            onOpenChange={open => {
                if (!open) episodeNotFoundCard.close()
            }}
            contentClass="max-w-md sm:rounded-3xl"
            hideCloseButton
        >
            <div className="flex flex-col items-center text-center gap-3 py-2">
                <IoSadOutline className="text-6xl text-[--muted]" aria-hidden />
                <h3 className="text-xl font-bold">{EPISODE_NOT_FOUND_TEXT.title}</h3>
                <p className="text-[--muted]">{EPISODE_NOT_FOUND_TEXT.body}</p>
                <div className="flex flex-wrap justify-center gap-2 mt-3">
                    <Button intent="primary" onClick={episodeNotFoundCard.close} autoFocus>
                        OK
                    </Button>
                    {episodeNotFoundCard.canRetry() && (
                        <Button intent="gray-subtle" onClick={episodeNotFoundCard.tryAgain}>
                            Try again
                        </Button>
                    )}
                </div>
            </div>
        </Modal>
    )
}
