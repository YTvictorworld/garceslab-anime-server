package logging

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

// #100: a debrid link's host names the service; the Service variants hide it everywhere.
func TestRedactServiceText(t *testing.T) {
	require.Equal(t, "", RedactServiceURL(""))
	require.Equal(t, ServiceLink, RedactServiceURL("https://cdn3.torbox.example/dl/ep01.mkv?token=SECRET"))
	got := RedactServiceText(`Get "https://api.real-debrid.example/rest/1.0/torrents?auth_token=SECRET": dial tcp: lookup api.real-debrid.example: no such host; see https://cdn.alldebrid.example/x.`)
	require.Equal(t, `Get "debrid://…": dial tcp: lookup debrid-host: no such host; see debrid://….`, got)
	require.Equal(t, `{"link":"debrid://…","token":"<hidden>"}`,
		RedactServiceText(`{"link":"https:\/\/dl.premiumize.example\/x?k=1","token":"SECRET"}`))
	require.Equal(t, "magnet:?xt=urn:btih:abc&…", RedactServiceText("magnet:?xt=urn:btih:abc&tr=http://tracker.example/PASSKEY/announce"))
}

func TestRedactServiceError(t *testing.T) {
	inner := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.torbox.example", IsNotFound: true}}
	ue := &url.Error{Op: "Get", URL: "https://api.torbox.example/v1/api/torrents/requestdl?token=SECRET", Err: inner}
	sentinel := errors.New("sentinel")
	err := fmt.Errorf("debrid: Failed: %w", errors.Join(ue, sentinel, context.Canceled))
	r := RedactServiceError(err)
	require.NotContains(t, r.Error(), "torbox")
	require.NotContains(t, r.Error(), "SECRET")
	require.Contains(t, r.Error(), "lookup debrid-host")
	require.ErrorIs(t, r, sentinel)
	require.ErrorIs(t, r, context.Canceled)
	var found *url.Error
	require.True(t, errors.As(r, &found))
	require.Equal(t, ServiceLink, found.URL)
	require.NotContains(t, found.Error(), "torbox")

	// The inner error of a *url.Error, with the link it came from.
	r = RedactServiceErrorOf(inner, ue.URL)
	require.Equal(t, "dial tcp: lookup debrid-host: no such host", r.Error())
	require.Nil(t, RedactServiceError(nil))
}

// Test-server run (#100): a failed read printed the CDN's address ("dial tcp <ip>:443"). IP
// addresses are hidden too, but the server's own loopback addresses stay.
func TestRedactServiceTextHidesIPs(t *testing.T) {
	require.Equal(t, "dial tcp debrid-host:443: connect: connection refused",
		RedactServiceText("dial tcp 203.0.113.7:443: connect: connection refused"))
	require.Equal(t, "dial tcp [debrid-host]:443: i/o timeout", RedactServiceText("dial tcp [2001:db8::1]:443: i/o timeout"))
	require.Equal(t, "dial tcp 127.0.0.1:43211: connection refused", RedactServiceText("dial tcp 127.0.0.1:43211: connection refused"))
	require.Equal(t, "version 1.2.3.4.5 stays", RedactServiceText("version 1.2.3.4.5 stays"))
}
