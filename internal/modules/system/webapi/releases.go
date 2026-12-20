package webapi

import (
	"bufio"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"seanime/internal/shared/httpx"
	"seanime/internal/updater"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/labstack/echo/v4"
	"github.com/samber/lo"
)

// HandleInstallLatestUpdate
//
//	@summary installs the latest update.
//	@desc This will install the latest update and launch the new version.
//	@route /api/v1/install-update [POST]
//	@returns webapi.Status
func (h *Handler) HandleInstallLatestUpdate(c echo.Context) error {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return httpx.Error(c, errors.New("self-updating is not supported on mobile platforms"))
	}

	if h.App.Updater().IsDisabled() {
		return httpx.Error(c, errors.New("self-updating is disabled in Garceslab Anime"))
	}

	if err := h.Security.GuardPrivilegedLocalExecution(c); err != nil {
		return err
	}

	type body struct {
		FallbackDestination string `json:"fallback_destination"`
	}
	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	go func() {
		time.Sleep(2 * time.Second)
		h.App.SelfUpdater().StartSelfUpdate(b.FallbackDestination, h.App.Updater().UpdateChannel())
	}()

	status := h.NewStatus(c)
	status.Updating = true

	time.Sleep(1 * time.Second)

	return httpx.Data(c, status)
}

// HandleCheckForUpdates
//
//	@summary forces a re-check for updates and returns the result.
//	@desc This resets the update cache and performs a fresh check for updates.
//	@desc If an error occurs, it will return an empty update.
//	@route /api/v1/check-for-updates [POST]
//	@returns updater.Update
func (h *Handler) HandleCheckForUpdates(c echo.Context) error {
	u := h.App.Updater()
	if u == nil { // no updater: nothing to check, the documented "empty update"
		return httpx.Data(c, &updater.Update{})
	}

	// Temporarily enable update checking (bypasses disableUpdateCheck setting). Garceslab Anime:
	// the settings are nil until they are first saved (a new server, the mobile server), and
	// Seanime read them here unchecked, a nil pointer panic answered as a 500 (#348); without
	// settings the update check is on, its default.
	u.SetEnabled(true)
	defer u.SetEnabled(!h.App.Settings().GetLibrary().DisableUpdateCheck)

	u.ShouldRefetchReleases()

	update, err := u.GetLatestUpdate()
	if err != nil {
		return httpx.Data(c, &updater.Update{})
	}

	return httpx.Data(c, update)
}

// HandleGetLatestUpdate
//
//	@summary returns the latest update.
//	@desc This will return the latest update.
//	@desc If an error occurs, it will return an empty update.
//	@route /api/v1/latest-update [GET]
//	@returns updater.Update
func (h *Handler) HandleGetLatestUpdate(c echo.Context) error {
	update, err := h.App.Updater().GetLatestUpdate()
	if err != nil {
		return httpx.Data(c, &updater.Update{})
	}

	return httpx.Data(c, update)
}

type changelogItem struct {
	Version string   `json:"version"`
	Lines   []string `json:"lines"`
}

// HandleGetChangelog
//
//	@summary returns the changelog for versions greater than or equal to the given version.
//	@route /api/v1/changelog [GET]
//	@param before query string true "The version to get the changelog for."
//	@returns string
func (h *Handler) HandleGetChangelog(c echo.Context) error {
	before := c.QueryParam("before")
	after := c.QueryParam("after")

	key := fmt.Sprintf("%s-%s", before, after)

	cached, ok := h.changelogCache.Get(key)
	if ok {
		return httpx.Data(c, cached)
	}

	changelogBody, err := http.Get("https://raw.githubusercontent.com/YTvictorworld/garceslab-anime-server/main/CHANGELOG.md")
	if err != nil {
		return httpx.Data(c, []*changelogItem{})
	}
	defer changelogBody.Body.Close()

	changelog := []*changelogItem{}

	scanner := bufio.NewScanner(changelogBody.Body)

	var version string
	var body []string
	var blockOpen bool

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "## ") {
			if blockOpen {
				changelog = append(changelog, &changelogItem{
					Version: version,
					Lines:   body,
				})
			}

			version = strings.TrimPrefix(line, "## ")
			version = strings.TrimLeft(version, "v")
			body = []string{}
			blockOpen = true
		} else if blockOpen {
			if strings.TrimSpace(line) == "" {
				continue
			}

			body = append(body, line)
		}
	}

	if blockOpen {
		changelog = append(changelog, &changelogItem{
			Version: version,
			Lines:   body,
		})
	}

	// e.g. get changelog after 2.7.0
	if after != "" {
		changelog = lo.Filter(changelog, func(item *changelogItem, index int) bool {
			afterVersion, err := semver.NewVersion(after)
			if err != nil {
				return false
			}

			version, err := semver.NewVersion(item.Version)
			if err != nil {
				return false
			}

			return version.GreaterThan(afterVersion)
		})
	}

	// e.g. get changelog before 2.7.0
	if before != "" {
		changelog = lo.Filter(changelog, func(item *changelogItem, index int) bool {
			beforeVersion, err := semver.NewVersion(before)
			if err != nil {
				return false
			}

			version, err := semver.NewVersion(item.Version)
			if err != nil {
				return false
			}

			return version.LessThan(beforeVersion)
		})
	}

	h.changelogCache.Set(key, changelog)

	return httpx.Data(c, changelog)
}
