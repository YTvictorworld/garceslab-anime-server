package mobile

import (
	"embed"
	"fmt"
	"net"
	"os"
	"runtime/debug"
	"seanime/internal/core"
	"seanime/internal/handlers"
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

		flags := core.SeanimeFlags{
			DataDir:          dataDir,
			Port:             port,
			IsDesktopSidecar: false,
		}

		startingUp.Store(true)
		app := newApp(flags)
		startingUp.Store(false)

		app.InitLogging(false)

		echoApp := core.NewEchoApp(app, &WebFS)

		initRoutes(app, echoApp)

		core.RunEchoServer(app, echoApp)
	}()
}

// newApp builds the app the way the mobile server runs it: with the playback module (the
// players and the debrid client), wired as in the normal server (internal/host).
func newApp(flags core.SeanimeFlags) *core.App {
	return core.NewApp(host.MobileConfigOptions(flags), nil)
}

// initRoutes mounts the legacy routes and the playback module's routes (the per-device manual
// tracking) under the same /api/v1 group, as the normal server does.
func initRoutes(app *core.App, e *echo.Echo) {
	handlers.InitRoutesWithModules(app, e, host.MobileModuleRoutes(app))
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
