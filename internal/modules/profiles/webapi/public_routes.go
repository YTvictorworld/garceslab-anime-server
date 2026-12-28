package webapi

import "strings"

// Routes reachable without a profile when enforcement is on (§3.2): the selector and
// first-run setup, status, avatars, the public (anonymous AniList) catalog and stream
// URLs. Everything else touches user data and requires a profile.
//
// Keys are "METHOD route-template". Stream routes are matched by prefix below.
func isPublicRouteKey(key string) bool {
	switch key {
	case "GET /api/v1/status",
		"GET /api/v1/profiles",
		"POST /api/v1/profiles", // first-run "Create your profile"
		"POST /api/v1/profiles/:id/select",
		"POST /api/v1/profiles/logout",
		"GET /api/v1/avatars",
		"GET /api/v1/image-proxy",
		"GET /api/v1/anilist/media-details/:id",
		"GET /api/v1/anilist/studio-details/:id",
		"POST /api/v1/anilist/list-anime",
		"POST /api/v1/anilist/list-recent-anime",
		"GET /api/v1/anilist/cache-layer/status",
		"GET /api/v1/search/suggest",               // title suggestions from the local index (no user data)
		"GET /api/v1/anime/episode-collection/:id", // public episode metadata
		"GET /api/v1/anime/episode-tags/:id",       // canon/filler/recap tags from MAL data (no user data)
		"GET /events":                              // the websocket handler authenticates itself
		return true
	}
	return false
}

// Stream URLs are fetched by players that can't send headers; they keep using the
// server password HMAC (?token=) and, from phase 2, ?lane=.
func publicPrefixes() []string {
	return []string{
		"/api/v1/proxy",
		"/api/v1/directstream/stream",
		"/api/v1/directstream/att/",
		"/api/v1/mediastream/transcode/",
		"/api/v1/mediastream/subs/",
		"/api/v1/mediastream/att/",
		"/api/v1/mediastream/direct",
		"/api/v1/mediastream/file",
		"/api/v1/torrentstream/stream/",
		// Garceslab Anime (#100): a playback session's playlists and segments, opened by the
		// session's own token (bound to its viewer and these paths); a native HLS player sends no
		// header or cookie, so no profile either.
		"/api/v1/playback/hls/",
	}
}

// IsPublicRoute reports whether a route can be used without a profile.
func IsPublicRoute(method, route string) bool {
	if method == "HEAD" {
		method = "GET"
	}
	if isPublicRouteKey(method + " " + route) {
		return true
	}
	for _, p := range publicPrefixes() {
		if strings.HasPrefix(route, p) {
			return true
		}
	}
	return false
}
