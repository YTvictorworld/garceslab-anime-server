package mobile

import (
	"embed"
	"fmt"
	"net"
	"os"
	"runtime/debug"
	"seanime/internal/host"
	"strconv"

	"github.com/labstack/echo/v4"
)

//go:embed all:web
var WebFS embed.FS

func StartServer(dataDir string, cacheDir string, port int) {
	clearFailure()

	go func() {
		defer func() {
			startingUp.Store(false)
			if r := recover(); r != nil {
				writeCrashReport("panic", fmt.Sprintf("panic: %v\n\n%s", r, debug.Stack()))
				reportFailure(fmt.Sprintf("panic: %v", r))
			}
		}()

		if portInUse(port) {
			reason := fmt.Sprintf("Port %d is being used by another app. Close that app or change the port in the configuration, then start again.", port)
			writeCrashReport("fatal", reason)
			reportFailure(reason)
			return
		}

		_ = os.Setenv("SEANIME_DATA_DIR", dataDir)
		_ = os.Setenv("SEANIME_WORKING_DIR", dataDir)

		startingUp.Store(true)
		app := newApp(dataDir, port)
		startingUp.Store(false)

		app.InitLogging(false)

		echoApp := host.NewMobileEchoApp(app, &WebFS)

		initRoutes(app, echoApp)

		host.RunMobileEchoServer(app, echoApp)
	}()
}

// newApp builds the app the way the mobile server runs it: with the playback module (the
// players and the debrid client), wired as in the normal server (internal/host).
func newApp(dataDir string, port int) *host.MobileApp {
	return host.NewMobileApp(dataDir, port)
}

// initRoutes mounts the legacy routes and the playback module's routes (the per-device manual
// tracking) under the same /api/v1 group, as the normal server does.
func initRoutes(app *host.MobileApp, e *echo.Echo) {
	host.InitMobileRoutes(app, e)
}

func portInUse(port int) bool {
	if port <= 0 {
		return false
	}
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = listener.Close()
	return false
}
