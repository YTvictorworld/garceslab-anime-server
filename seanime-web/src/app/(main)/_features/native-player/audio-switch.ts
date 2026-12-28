// Garceslab Anime (#100, §9.3): how the audio menu switches tracks. Pure (audio-switch.test.ts).
//
// Test-server run: in Chrome, during direct play, picking the second audio track reset the video
// to 0:00 and kept the first track: the menu took the browser's own switch (the media element's
// audioTracks), which Chromium exposes in some builds but doesn't honour for a Matroska file it
// plays through its WebM reader. A browser that can't really switch (Chromium always; any browser
// without audioTracks; one whose check didn't say) now starts the episode again through the
// server with that track, at the same moment.

/** Whether the browser's own audio track switch works for a file it plays directly. */
export function browserSwitchesAudioTracks(env: { isChromium: boolean, hasAudioTracksApi: boolean }): boolean {
    return env.hasAudioTracksApi && !env.isChromium
}

export type AudioSwitchMode =
/** A playback session (HLS): hls.js switches its renditions. */
    | "hls"
    /** The browser switches the track of the file it plays. */
    | "browser"
    /** The episode starts again through the server with the track (repackaged). */
    | "restart"
    /** None works here: the menu says so (TV or external player). */
    | "unavailable"

export function audioSwitchMode(o: {
    isHls: boolean
    /** What the browser check said (null: no check, e.g. it failed); else what the browser is. */
    canSwitchAudioTracks: boolean | null | undefined
    browserFallback: boolean
    restartAvailable: boolean
}): AudioSwitchMode {
    if (o.isHls) return "hls"
    const canSwitch = o.canSwitchAudioTracks ?? o.browserFallback
    if (canSwitch) return "browser"
    return o.restartAvailable ? "restart" : "unavailable"
}
