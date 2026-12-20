package webapi

import (
	"os"
	"path/filepath"
	"runtime"
	"seanime/internal/shared/httpx"
	"seanime/internal/util"

	"github.com/labstack/echo/v4"
)

// HandleOpenInExplorer
//
//	@summary opens the given directory in the file explorer.
//	@desc It returns 'true' whether the operation was successful or not.
//	@route /api/v1/open-in-explorer [POST]
//	@returns bool
func (h *WebHandler) HandleOpenInExplorer(c echo.Context) error {

	type body struct {
		Path string `json:"path"`
	}

	p := new(body)
	if err := c.Bind(p); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.Security.GuardPrivilegedLocalExecution(c); err != nil {
		return err
	}

	stat, err := os.Stat(p.Path)
	if err != nil {
		return httpx.Error(c, err)
	}
	if !stat.IsDir() {
		p.Path = filepath.Dir(p.Path)
	}

	OpenDirInExplorer(p.Path)

	return httpx.Data(c, true)
}

func OpenDirInExplorer(dir string) {
	if dir == "" {
		return
	}

	cmd := ""
	var args []string

	switch runtime.GOOS {
	case "windows":
		cmd = "cmd"
		args = []string{"/c", "start", "", filepath.FromSlash(dir)}
	case "darwin":
		cmd = "open"
		args = []string{dir}
	case "linux":
		cmd = "xdg-open"
		args = []string{dir}
	default:
		return
	}
	cmdObj := util.NewCmd(cmd, args...)
	cmdObj.Stdout = os.Stdout
	cmdObj.Stderr = os.Stderr
	_ = cmdObj.Run()
}
