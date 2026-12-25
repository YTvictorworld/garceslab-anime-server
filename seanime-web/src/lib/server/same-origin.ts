// Garceslab Anime (#373): the web always stays on the server it was loaded from. Navigations of
// the password flow (to the password page, and back home after the password) go through this:
// a path on the page's own origin, never another host, whatever the path looks like (an absolute
// URL, "//host", a stored value).

/** An absolute URL for path on origin; another origin's URL falls back to origin's home. */
export function sameOriginUrl(path: string, origin: string): string {
    const home = new URL("/", origin)
    let url: URL
    try {
        url = new URL(path, home)
    }
    catch {
        return home.href
    }
    return url.origin === home.origin ? url.href : home.href
}

/** sameOriginUrl on the current page's origin. */
export function pageUrl(path: string): string {
    return sameOriginUrl(path, window.location.origin)
}
