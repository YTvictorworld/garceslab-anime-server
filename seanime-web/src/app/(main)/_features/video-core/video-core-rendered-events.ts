// Garceslab Anime: where each event of the subtitle track on screen sits in the libass renderer.
// After a setTrack the renderer has no events, and each createEvent appends one, so a track's
// events can be updated in place (setEvent at their index) when a later version replaces them
// (the server's translation replacing the original shown while waiting), instead of redrawing
// the whole track, which flickers. Pure (video-core-rendered-events.test.ts).

export class RenderedEvents {
    private readonly index = new Map<string, number>()
    private count = 0

    constructor(readonly track: number) {}

    /** An event was appended to the renderer (key null: not one that can be replaced). */
    appended(key: string | null) {
        if (key !== null) this.index.set(key, this.count)
        this.count++
    }

    indexOf(key: string): number | undefined {
        return this.index.get(key)
    }

    get size(): number {
        return this.count
    }
}

export type UpsertAction = "store" | "append" | "replace-in-place" | "redraw"

/**
 * What to do with an event given to a track: only store it (the track isn't on screen), append
 * it (new), update it in place (known place), or redraw the track (place unknown).
 */
export function upsertAction(opts: { onScreen: boolean, existed: boolean, rendered: RenderedEvents | null, track: number, key: string }): UpsertAction {
    if (!opts.onScreen) return "store"
    if (!opts.existed) return "append"
    if (opts.rendered && opts.rendered.track === opts.track && opts.rendered.indexOf(opts.key) !== undefined) return "replace-in-place"
    return "redraw"
}

/**
 * The stored events a populate still draws after a setTrack: every one except those drawn since
 * (a line that arrived during the awaited style customization), so none is drawn twice and the
 * recorded places stay right.
 */
export function eventsToPopulate<T>(rendered: RenderedEvents | null, entries: Iterable<[string, T]>): [string, T][] {
    const out: [string, T][] = []
    for (const entry of entries) {
        if (rendered && rendered.indexOf(entry[0]) !== undefined) continue
        out.push(entry)
    }
    return out
}
