// Garceslab Anime (#100): feeds a video element's events to an OriginalStallWatch and calls
// onStepDown once when the original stalls (the rules are original-stall.ts's). Used for Auto's
// copied original and for direct play.

import { OriginalStallWatch } from "./original-stall"

/** Starts watching; the returned function stops. onStepDown gets the watch (mediaArrived). */
export function watchVideoStalls(video: HTMLVideoElement, onStepDown: (watch: OriginalStallWatch) => void): () => void {
    const watch = new OriginalStallWatch(Date.now())
    let done = false
    const stepDown = () => {
        if (done) return
        done = true
        onStepDown(watch)
    }
    const onPlaying = () => watch.playing(Date.now())
    const onPause = () => watch.pause()
    const onLoaded = () => watch.loaded(Date.now())
    const onSeeking = () => watch.seeking(Date.now())
    const onWaiting = () => {
        if (watch.waiting(Date.now())) stepDown()
    }
    if (video.readyState >= 1) watch.loaded(Date.now())
    if (!video.paused && video.readyState >= 3) watch.playing(Date.now())
    video.addEventListener("playing", onPlaying)
    video.addEventListener("pause", onPause)
    video.addEventListener("loadedmetadata", onLoaded)
    video.addEventListener("seeking", onSeeking)
    video.addEventListener("waiting", onWaiting)
    const timer = window.setInterval(() => {
        if (watch.check(Date.now(), video.paused)) stepDown()
    }, 1000)
    return () => {
        video.removeEventListener("playing", onPlaying)
        video.removeEventListener("pause", onPause)
        video.removeEventListener("loadedmetadata", onLoaded)
        video.removeEventListener("seeking", onSeeking)
        video.removeEventListener("waiting", onWaiting)
        window.clearInterval(timer)
    }
}
