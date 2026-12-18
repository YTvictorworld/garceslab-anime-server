package scanner

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"seanime/internal/parked/scanner/contracts"
	"seanime/internal/shared/parking"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// Every parked route answers 501 feature_parked, with or without a body.
func TestRoutesAnswerFeatureParked(t *testing.T) {
	e := echo.New()
	New().Routes(e.Group("/api/v1"))
	routes := e.Routes()
	if len(routes) != 4 {
		t.Fatalf("%d routes, want 4", len(routes))
	}
	want := `{"error":"Local library scanner: this feature is parked in Garceslab Anime","code":"feature_parked"}` + "\n"
	for _, r := range routes {
		for _, body := range []string{"", `{"enhanced":true,"paths":["/a"],"mediaId":21}`} {
			req := httptest.NewRequest(r.Method, r.Path, strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotImplemented || rec.Body.String() != want {
				t.Errorf("%s %s = %d %q, want 501 %q", r.Method, r.Path, rec.Code, rec.Body.String(), want)
			}
		}
	}
}

func TestScannerIsSwitchedOff(t *testing.T) {
	m := New()
	ctx := context.Background()
	lfs, err := m.Scanner().Scan(ctx, contracts.ScanOptions{Enhanced: true})
	_, err2 := m.Scanner().ManualMatch(ctx, []string{"/a"}, 21)
	for i, err := range []error{err, err2} {
		if !errors.Is(err, parking.ErrParked) {
			t.Errorf("call %d: %v, want ErrParked", i, err)
		}
	}
	if lfs != nil {
		t.Error("values from a switched-off implementation")
	}
	m.AutoScanner().Notify()
	m.AutoScanner().RunNow()
	if m.Name() != "scanner" || !m.Parked() || m.Start(ctx) != nil || m.Stop(ctx) != nil {
		t.Error("lifecycle")
	}
}
