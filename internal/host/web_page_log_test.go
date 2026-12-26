package host

// The page loads of the web interface (served as index.html by the static middleware after the
// router's 404) aren't logged as errors (#373: "GET /public/auth" showed as a 404 error twice in
// the test server's log while the page loaded fine).

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsWebPageRequest(t *testing.T) {
	for _, tt := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/public/auth", true},
		{http.MethodGet, "/settings", true},
		{http.MethodHead, "/", true},
		{http.MethodGet, "/api/v1/status", false},
		{http.MethodGet, "/api", false},
		{http.MethodGet, "/events", false},
		{http.MethodPost, "/public/auth", false},
		{http.MethodGet, "/apiary", true},
	} {
		assert.Equal(t, tt.want, isWebPageRequest(tt.method, tt.path), "%s %s", tt.method, tt.path)
	}
}
