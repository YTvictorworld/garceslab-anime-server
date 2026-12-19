package httputil

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeLinkToken stands for the token a debrid service puts in its download links; it is fake and
// must never reach an error text (#278).
const fakeLinkToken = "FAKELINKTOKEN278"

// droppingServer closes every connection, so requests fail with Go's error, which quotes the
// whole URL.
func droppingServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// #278: the read seeker's errors (opening, reading, sizing, a malformed link) never show the
// link's token.
func TestReadSeekerErrorsNeverShowTheLinkToken(t *testing.T) {
	srv := droppingServer(t)
	link := srv.URL + "/dl/file.mkv?token=" + fakeLinkToken + "&id=1"

	errs := map[string]error{}
	_, errs["open"] = NewHttpReadSeekerFromURLWithHeaders(link, nil)
	_, errs["malformed link"] = NewHttpReadSeekerFromURLWithHeaders("https://dl example/x?token="+fakeLinkToken, nil)
	_, errs["malformed lazy link"] = NewLazyHttpReadSeekerFromURLWithHeaders("https://dl example/x?token="+fakeLinkToken, nil)

	lazy, err := NewLazyHttpReadSeekerFromURLWithHeaders(link, nil)
	if err != nil {
		t.Fatalf("lazy seeker: %v", err)
	}
	_, errs["read"] = lazy.Read(make([]byte, 16))
	_, errs["size"] = lazy.Seek(0, io.SeekEnd)

	for name, err := range errs {
		if err == nil {
			t.Errorf("%s: the setup should fail", name)
			continue
		}
		if strings.Contains(err.Error(), fakeLinkToken) {
			t.Errorf("%s: the error shows the token: %q", name, err.Error())
		}
	}
}
