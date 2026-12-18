package profiles

const (
	// HeaderName carries the profile token (web, Denshi, Tenji).
	HeaderName = "X-Seanime-Profile"
	// CookieName is the HttpOnly cookie set by the select endpoint (same-origin web).
	CookieName = "Seanime-Profile"
	// QueryParam carries the token on the websocket URL (/events), like id/proof.
	QueryParam = "profile"
)
