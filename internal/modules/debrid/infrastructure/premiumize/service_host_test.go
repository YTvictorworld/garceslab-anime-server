package premiumize

// #100: the server's logs and errors never name the debrid service, not even through its host
// (`Get "https://api.example/…": dial tcp: lookup api.example: no such host`). The requests go
// to the service's real address and fail at the name lookup, as without a network.

import (
	"bytes"
	"net"
	"net/http"
	"regexp"
	"sync"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type lookupFails struct{}

func (lookupFails) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: r.URL.Hostname(), IsNotFound: true}}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestServiceHostNeverInLogsOrErrors(t *testing.T) {
	logs := &lockedBuffer{}
	logger := zerolog.New(logs).Level(zerolog.TraceLevel)
	p := NewPremiumize(&logger, nil).(*Premiumize)
	p.client.Transport = lookupFails{}
	authErr := p.Authenticate("FAKE-KEY")
	_, err := p.GetTorrents()
	require.Error(t, err)
	name := regexp.MustCompile(`(?i)premiumize`)
	host := regexp.MustCompile(regexp.QuoteMeta(mustHost(t, p.baseUrl)))
	for _, text := range []string{err.Error(), logs.String(), errText(authErr)} {
		require.False(t, name.MatchString(text), "names the service: %s", text)
		require.False(t, host.MatchString(text), "shows the host: %s", text)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func mustHost(t *testing.T, raw string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, raw, nil)
	require.NoError(t, err)
	return req.URL.Hostname()
}
