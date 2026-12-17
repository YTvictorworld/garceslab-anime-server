package anilistapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/util/limiter"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
)

// Characterization tests (refactor step S-17b, which moves this package into the catalog
// module): they lock what the AniList client does today, right or wrong. Nothing here talks to
// the real AniList API and no real token is used: requests go to a local test server
// (fakeAniListServer) or to an in-memory client (customQueryRecorder).

// fakeAniListRequest is one request the fake AniList server received.
type fakeAniListRequest struct {
	OperationName string
	Query         string
	Variables     json.RawMessage
	Authorization string
	Headers       http.Header
}

// fakeAniListResponse is what the fake server answers to one operation.
type fakeAniListResponse struct {
	Status  int
	Body    string
	Gzip    bool
	Headers map[string]string
}

// fakeAniListServer is a local GraphQL endpoint standing in for AniList. It answers each
// operation (by its operationName, or "" for a request without one) with a canned body and
// records what it received.
type fakeAniListServer struct {
	*httptest.Server
	transport *Transport // the AniList request state pointed at this server

	mu        sync.Mutex
	responses map[string]fakeAniListResponse
	requests  []fakeAniListRequest
}

// newFakeAniListServer starts the fake server on a new transport (see newFakeAniListServerOn).
func newFakeAniListServer(t *testing.T) *fakeAniListServer {
	t.Helper()
	return newFakeAniListServerOn(t, NewTransport())
}

// newFakeAniListServerOn starts the fake server and points the transport's request provider
// at it (the custom AniList API option). The official provider is restored when the test ends.
func newFakeAniListServerOn(t *testing.T, transport *Transport) *fakeAniListServer {
	t.Helper()

	s := &fakeAniListServer{responses: map[string]fakeAniListResponse{}, transport: transport}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)

	if err := transport.UseCustomAPI(CustomClientConfig{Name: "fake", Endpoint: s.URL}); err != nil {
		t.Fatalf("pointing the client at the fake server: %v", err)
	}
	t.Cleanup(transport.UseOfficialAPI)

	return s
}

func (s *fakeAniListServer) respond(operation string, body string) {
	s.respondWith(operation, fakeAniListResponse{Status: http.StatusOK, Body: body})
}

func (s *fakeAniListServer) respondWith(operation string, resp fakeAniListResponse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.responses[operation] = resp
}

func (s *fakeAniListServer) received() []fakeAniListRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]fakeAniListRequest(nil), s.requests...)
}

func (s *fakeAniListServer) last(t *testing.T) fakeAniListRequest {
	t.Helper()
	reqs := s.received()
	if len(reqs) == 0 {
		t.Fatal("the fake AniList server received no request")
	}
	return reqs[len(reqs)-1]
}

func (s *fakeAniListServer) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Query         string          `json:"query"`
		OperationName string          `json:"operationName"`
		Variables     json.RawMessage `json:"variables"`
	}
	_ = json.Unmarshal(raw, &body)

	s.mu.Lock()
	s.requests = append(s.requests, fakeAniListRequest{
		OperationName: body.OperationName,
		Query:         body.Query,
		Variables:     body.Variables,
		Authorization: r.Header.Get("Authorization"),
		Headers:       r.Header.Clone(),
	})
	resp, ok := s.responses[body.OperationName]
	s.mu.Unlock()

	if !ok {
		resp = fakeAniListResponse{Status: http.StatusOK, Body: `{"data":null,"errors":[{"message":"no canned answer for ` + body.OperationName + `"}]}`}
	}
	for k, v := range resp.Headers {
		w.Header().Set(k, v)
	}
	status := resp.Status
	if status == 0 {
		status = http.StatusOK
	}
	if resp.Gzip {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = zw.Write([]byte(resp.Body))
		_ = zw.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(status)
		_, _ = w.Write(buf.Bytes())
		return
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, resp.Body)
}

// customQueryRecorder is an in-memory AniList client for the helpers that only use
// CustomQuery (ListAnimeM, ListMangaM, ListRecentAiringAnimeM, ListMissedSequels). It records
// each request body and answers with a fixed value. Any other method panics (nil interface).
type customQueryRecorder struct {
	anilist.AnilistClient

	mu     sync.Mutex
	bodies [][]byte
	tokens [][]string
	answer interface{}
	err    error
}

func (c *customQueryRecorder) CustomQuery(body []byte, _ *zerolog.Logger, token ...string) (interface{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bodies = append(c.bodies, append([]byte(nil), body...))
	c.tokens = append(c.tokens, append([]string(nil), token...))
	return c.answer, c.err
}

// lastRequest decodes the last recorded body into its query and variables.
func (c *customQueryRecorder) lastRequest(t *testing.T) (string, map[string]interface{}) {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bodies) == 0 {
		t.Fatal("CustomQuery was not called")
	}
	var req struct {
		Query     string                 `json:"query"`
		Variables map[string]interface{} `json:"variables"`
	}
	if err := json.Unmarshal(c.bodies[len(c.bodies)-1], &req); err != nil {
		t.Fatalf("decoding the request body: %v", err)
	}
	return req.Query, req.Variables
}

func (c *customQueryRecorder) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

// decodeAnswer turns a JSON literal into the generic value CustomQuery returns (the "data"
// object of an AniList answer).
func decodeAnswer(t *testing.T, raw string) interface{} {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("decoding canned answer: %v", err)
	}
	return v
}

// testLogger discards everything.
func testLogger() *zerolog.Logger {
	l := zerolog.Nop()
	return &l
}

// newTestLimiter lets requests through almost at once.
func newTestLimiter() *limiter.Limiter {
	return limiter.NewLimiter(time.Millisecond, 100)
}
