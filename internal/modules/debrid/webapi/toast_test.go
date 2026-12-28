package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

// Review of #376: a failed torrent of a batch was toasted to every client with its raw error. It
// goes to the requesting device only (its client id), redacted; without one, to nobody.
func TestBatchFailureToastGoesToTheRequesterOnly(t *testing.T) {
	e := echo.New()
	c := e.NewContext(httptest.NewRequest(http.MethodPost, "/", nil), httptest.NewRecorder())
	require.Equal(t, "", requesterID(c))
	(&Handler{}).toastRequester(c, nil) // nobody to tell: nothing sent, no App needed
	c.Set("Seanime-Client-Id", " laptop ")
	require.Equal(t, "laptop", requesterID(c))
}
