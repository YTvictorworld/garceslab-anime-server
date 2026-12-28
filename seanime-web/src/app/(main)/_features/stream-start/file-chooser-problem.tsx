import { Button } from "@/components/ui/button"
import React from "react"
import { BiRefresh } from "react-icons/bi"
import { IoPlayCircle } from "react-icons/io5"
import { LuSparkles } from "react-icons/lu"
import { canPlayAnyway, type FileChooserProblem, fileChooserProblemTitle, fileChooserRetry } from "./file-chooser-state"

type FileChooserProblemViewProps = {
    problem: FileChooserProblem
    /** Asks the server for the files again (shown only when the server says it can work). */
    onRetry?: () => void
    refetching?: boolean
    /** Starts the release without picking a file (shown only when the server allows it). */
    onPlayAnyway?: () => void
    /** Picks the best release for the episode instead (with Play anyway). */
    onAutoSelect?: () => void
}

/**
 * Garceslab Anime: why a release's files can't be listed, in the server's words (server #151),
 * inside the file chooser. A release that isn't ready yet can still play when the server says so:
 * "Play anyway" starts it without a file, "Auto-select" picks the best release instead. Retry only
 * when the server says another try can work. The web's version of the TV app's file chooser problem.
 */
export function FileChooserProblemView({ problem, onRetry, refetching = false, onPlayAnyway, onAutoSelect }: FileChooserProblemViewProps) {
    const playAnyway = canPlayAnyway(problem)
    const retry = onRetry ? fileChooserRetry(problem, refetching) : "hidden"

    return (
        <div className="flex flex-col items-center text-center gap-4 py-12 px-4" role="status">
            <h3 className="text-lg font-semibold">{fileChooserProblemTitle(problem)}</h3>
            <p className="text-[--muted] max-w-xl">{problem.message}</p>
            {(playAnyway || retry !== "hidden") && (
                <div className="flex flex-wrap justify-center gap-2 mt-2">
                    {playAnyway && onPlayAnyway && (
                        <Button intent="primary" leftIcon={<IoPlayCircle className="text-xl" />} onClick={onPlayAnyway}>
                            Play anyway
                        </Button>
                    )}
                    {playAnyway && onAutoSelect && (
                        <Button intent="gray-subtle" leftIcon={<LuSparkles className="text-lg" />} onClick={onAutoSelect}>
                            Auto-select
                        </Button>
                    )}
                    {retry !== "hidden" && (
                        <Button
                            intent="gray-subtle"
                            leftIcon={<BiRefresh className="text-xl" />}
                            loading={retry === "retrying"}
                            onClick={() => {
                                if (retry === "ready") onRetry?.()
                            }}
                        >
                            {retry === "retrying" ? "Retrying..." : "Retry"}
                        </Button>
                    )}
                </div>
            )}
        </div>
    )
}
