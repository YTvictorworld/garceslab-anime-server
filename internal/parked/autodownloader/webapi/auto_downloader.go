// Package webapi keeps the routes of the auto-downloader, a parked feature (see ../README.md): its
// rules, profiles and queued items, and running it (or a simulation). The handlers keep their
// names, @route comments and request bodies, and the file keeps the name auto_downloader.go, so the
// generated API types of the web (API_ENDPOINTS.AUTO_DOWNLOADER) don't change. Every route answers
// 501 feature_parked. Saving the auto-downloader settings (PATCH /settings/auto-downloader) is not
// here: it is part of the app settings and still works (the settings module's webapi/settings.go).
package webapi

import (
	"seanime/internal/modules/catalog/contracts/anime"
	"seanime/internal/parked/autodownloader/contracts"
	"seanime/internal/parked/autodownloader/models"
	"seanime/internal/shared/parking"

	"github.com/labstack/echo/v4"
)

// Feature is the name in the answer of every route.
const Feature = "Auto-downloader"

// Handler serves the parked routes.
type Handler struct{}

// NewHandler returns the parked routes' handlers.
func NewHandler() *Handler { return &Handler{} }

// The routes return or take these types (see their @returns and bodies).
var (
	_ *anime.AutoDownloaderRule
	_ *anime.AutoDownloaderProfile
	_ *contracts.SimulationResult
	_ *models.AutoDownloaderItem
)

// HandleRunAutoDownloader
//
//	@summary tells the AutoDownloader to check for new episodes if enabled.
//	@desc This will run the AutoDownloader if it is enabled.
//	@desc It does nothing if the AutoDownloader is disabled.
//	@route /api/v1/auto-downloader/run [POST]
//	@returns bool
func (h *Handler) HandleRunAutoDownloader(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleRunAutoDownloader
//
//	@summary runs the AutoDownloader in simulation mode and returns the results.
//	@desc It does nothing if the AutoDownloader is disabled.
//	@route /api/v1/auto-downloader/run/simulation [POST]
//	@returns []contracts.SimulationResult
func (h *Handler) HandleRunAutoDownloaderSimulation(c echo.Context) error {
	type body struct {
		RuleIds []uint `json:"ruleIds"`
	}
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderRule
//
//	@summary returns the rule with the given DB id.
//	@desc This is used to get a specific rule, useful for editing.
//	@route /api/v1/auto-downloader/rule/{id} [GET]
//	@param id - int - true - "The DB id of the rule"
//	@returns anime.AutoDownloaderRule
func (h *Handler) HandleGetAutoDownloaderRule(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderRulesByAnime
//
//	@summary returns the rules with the given media id.
//	@route /api/v1/auto-downloader/rule/anime/{id} [GET]
//	@param id - int - true - "The AniList anime id of the rules"
//	@returns []anime.AutoDownloaderRule
func (h *Handler) HandleGetAutoDownloaderRulesByAnime(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderRules
//
//	@summary returns all rules.
//	@desc This is used to list all rules. It returns an empty slice if there are no rules.
//	@route /api/v1/auto-downloader/rules [GET]
//	@returns []anime.AutoDownloaderRule
func (h *Handler) HandleGetAutoDownloaderRules(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleCreateAutoDownloaderRule
//
//	@summary creates a new rule.
//	@desc The body should contain the same fields as entities.AutoDownloaderRule.
//	@desc It returns the created rule.
//	@route /api/v1/auto-downloader/rule [POST]
//	@returns anime.AutoDownloaderRule
func (h *Handler) HandleCreateAutoDownloaderRule(c echo.Context) error {
	type body struct {
		Rule anime.AutoDownloaderRule `json:"rule"`
	}
	return parking.Respond(c, Feature)
}

// HandleUpdateAutoDownloaderRule
//
//	@summary updates a rule.
//	@desc The body should contain the same fields as entities.AutoDownloaderRule.
//	@desc It returns the updated rule.
//	@route /api/v1/auto-downloader/rule [PATCH]
//	@returns anime.AutoDownloaderRule
func (h *Handler) HandleUpdateAutoDownloaderRule(c echo.Context) error {
	type body struct {
		Rule *anime.AutoDownloaderRule `json:"rule"`
	}
	return parking.Respond(c, Feature)
}

// HandleDeleteAutoDownloaderRule
//
//	@summary deletes a rule.
//	@desc It returns 'true' if the rule was deleted.
//	@route /api/v1/auto-downloader/rule/{id} [DELETE]
//	@param id - int - true - "The DB id of the rule"
//	@returns bool
func (h *Handler) HandleDeleteAutoDownloaderRule(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderProfiles
//
//	@summary returns all profiles.
//	@route /api/v1/auto-downloader/profiles [GET]
//	@returns []anime.AutoDownloaderProfile
func (h *Handler) HandleGetAutoDownloaderProfiles(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderProfile
//
//	@summary returns the profile with the given DB id.
//	@route /api/v1/auto-downloader/profile/{id} [GET]
//	@param id - int - true - "The DB id of the profile"
//	@returns anime.AutoDownloaderProfile
func (h *Handler) HandleGetAutoDownloaderProfile(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleCreateAutoDownloaderProfile
//
//	@summary creates a new profile.
//	@route /api/v1/auto-downloader/profile [POST]
//	@returns anime.AutoDownloaderProfile
func (h *Handler) HandleCreateAutoDownloaderProfile(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleUpdateAutoDownloaderProfile
//
//	@summary updates a profile.
//	@route /api/v1/auto-downloader/profile [PATCH]
//	@returns anime.AutoDownloaderProfile
func (h *Handler) HandleUpdateAutoDownloaderProfile(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleDeleteAutoDownloaderProfile
//
//	@summary deletes a profile.
//	@route /api/v1/auto-downloader/profile/{id} [DELETE]
//	@param id - int - true - "The DB id of the profile"
//	@returns bool
func (h *Handler) HandleDeleteAutoDownloaderProfile(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleGetAutoDownloaderItems
//
//	@summary returns all queued items.
//	@desc Queued items are episodes that are downloaded but not scanned or not yet downloaded.
//	@desc The AutoDownloader uses these items in order to not download the same episode twice.
//	@route /api/v1/auto-downloader/items [GET]
//	@returns []models.AutoDownloaderItem
func (h *Handler) HandleGetAutoDownloaderItems(c echo.Context) error {
	return parking.Respond(c, Feature)
}

// HandleDeleteAutoDownloaderItem
//
//	@summary delete a queued item.
//	@desc This is used to remove a queued item from the list.
//	@desc Returns 'true' if the item was deleted.
//	@route /api/v1/auto-downloader/item [DELETE]
//	@param id - int - true - "The DB id of the item"
//	@returns bool
func (h *Handler) HandleDeleteAutoDownloaderItem(c echo.Context) error {
	type body struct {
		ID uint `json:"id"`
	}
	return parking.Respond(c, Feature)
}
