package webapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"seanime/internal/constants"
	"seanime/internal/events"
	extension_repo "seanime/internal/modules/extensions/application/extensionrepo"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/security"
	"seanime/internal/shared/httpx"
	"seanime/internal/util"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
)

// The extension routes (/api/v1/extensions/...): installing, updating, enabling and listing the
// extensions, their user config and the plugin settings and permissions. Refactor step S-18b moved
// them here from internal/handlers/extensions.go; the file keeps that name, so the web's endpoint
// group (EXTENSIONS) doesn't change.

// Handler serves the extension routes.
type Handler struct {
	repository     *extension_repo.Repository
	wsEventManager events.WSEventManagerInterface
	ports          Ports

	// The pending plugin permission challenges, by challenge id (HandleGrantPluginPermissions).
	grantChallengesMu sync.Mutex
	grantChallenges   map[string]*pluginGrantChallenge
}

// NewHandler returns the handler of the extension routes.
func NewHandler(repository *extension_repo.Repository, wsEventManager events.WSEventManagerInterface, ports Ports) *Handler {
	return &Handler{
		repository:      repository,
		wsEventManager:  wsEventManager,
		ports:           ports,
		grantChallenges: make(map[string]*pluginGrantChallenge),
	}
}

// HandleFetchExternalExtensionData
//
//	@summary returns the extension data from the given manifest uri.
//	@route /api/v1/extensions/external/fetch [POST]
//	@returns extension.Extension
func (h *Handler) HandleFetchExternalExtensionData(c echo.Context) error {
	type body struct {
		ManifestURI string `json:"manifestUri"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	ext, err := h.repository.FetchExternalExtensionData(b.ManifestURI)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, ext)
}

// HandleInstallExternalExtension
//
//	@summary installs the extension from the given manifest uri.
//	@route /api/v1/extensions/external/install [POST]
//	@returns extension_repo.ExtensionInstallResponse
func (h *Handler) HandleInstallExternalExtension(c echo.Context) error {
	type body struct {
		ManifestURI string `json:"manifestUri"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	res, err := h.repository.InstallExternalExtension(b.ManifestURI)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, res)
}

// HandleInstallExternalExtensionRepository
//
//	@summary installs the extensions from the given repository uri.
//	@route /api/v1/extensions/external/install-repository [POST]
//	@returns extension_repo.RepositoryInstallResponse
func (h *Handler) HandleInstallExternalExtensionRepository(c echo.Context) error {
	type body struct {
		RepositoryURI string `json:"repositoryUri"`
		Install       bool   `json:"install"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	res, err := h.repository.InstallExternalExtensions(b.RepositoryURI, b.Install)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, res)
}

// HandleUninstallExternalExtension
//
//	@summary uninstalls the extension with the given ID.
//	@route /api/v1/extensions/external/uninstall [POST]
//	@returns bool
func (h *Handler) HandleUninstallExternalExtension(c echo.Context) error {
	type body struct {
		ID string `json:"id"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	err := h.repository.UninstallExternalExtension(b.ID)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleUpdateExtensionCode
//
//	@summary updates the extension code with the given ID and reloads the extensions.
//	@route /api/v1/extensions/external/edit-payload [POST]
//	@returns bool
func (h *Handler) HandleUpdateExtensionCode(c echo.Context) error {
	type body struct {
		ID      string `json:"id"`
		Payload string `json:"payload"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	err := h.repository.UpdateExtensionCode(b.ID, b.Payload)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleReloadExternalExtensions
//
//	@summary reloads the external extensions.
//	@route /api/v1/extensions/external/reload [POST]
//	@returns bool
func (h *Handler) HandleReloadExternalExtensions(c echo.Context) error {
	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	h.repository.ReloadAllExternalExtensions()
	return httpx.Data(c, true)
}

// HandleReloadExternalExtension
//
//	@summary reloads the external extension with the given ID.
//	@route /api/v1/extensions/external/reload [POST]
//	@returns bool
func (h *Handler) HandleReloadExternalExtension(c echo.Context) error {
	type body struct {
		ID string `json:"id"`
	}

	// Garceslab Anime (#291): "reload all" (HandleReloadExternalExtensions) is a POST to the same
	// path without a body or without an "id": the route is registered once and dispatches here.
	// An empty id is a bad request, not "reload all" (#294 review: a single reload with an empty
	// id would have stopped every plugin and provider in use).
	raw, err := io.ReadAll(io.LimitReader(c.Request().Body, 1<<20))
	if err != nil {
		return httpx.Error(c, err)
	}
	hasID, err := hasJSONField(raw, "id")
	if err != nil {
		return httpx.StatusError(c, http.StatusBadRequest, err)
	}
	if !hasID {
		return h.HandleReloadExternalExtensions(c)
	}
	c.Request().Body = io.NopCloser(bytes.NewReader(raw))

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	if strings.TrimSpace(b.ID) == "" {
		return httpx.StatusError(c, http.StatusBadRequest, errors.New("extension id is empty"))
	}

	h.repository.ReloadExternalExtension(b.ID)
	return httpx.Data(c, true)
}

// hasJSONField reports whether the JSON object raw has the field name (null counts as absent). An
// empty body has no fields; a body that isn't a JSON object is an error.
func hasJSONField(raw []byte, name string) (bool, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false, fmt.Errorf("invalid request body: %w", err)
	}
	v, ok := fields[name]
	return ok && string(bytes.TrimSpace(v)) != "null", nil
}

// HandleSetExternalExtensionDisabled
//
//	@summary enables or disables an external extension.
//	@route /api/v1/extensions/external/disabled [POST]
//	@returns bool
func (h *Handler) HandleSetExternalExtensionDisabled(c echo.Context) error {
	type body struct {
		ID       string `json:"id"`
		Disabled bool   `json:"disabled"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	if err := h.repository.SetExternalExtensionDisabled(b.ID, b.Disabled); err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

// HandleListExtensionData
//
//	@summary returns the loaded extensions
//	@route /api/v1/extensions/list [GET]
//	@returns []extension.Extension
func (h *Handler) HandleListExtensionData(c echo.Context) error {
	extensions := h.repository.ListExtensionData()
	return httpx.Data(c, extensions)
}

// HandleGetExtensionPayload
//
//	@summary returns the payload of the extension with the given ID.
//	@route /api/v1/extensions/payload/{id} [GET]
//	@returns string
func (h *Handler) HandleGetExtensionPayload(c echo.Context) error {
	payload := h.repository.GetExtensionPayload(c.Param("id"))
	return httpx.Data(c, payload)
}

// HandleListDevelopmentModeExtensions
//
//	@summary returns the development mode extensions
//	@route /api/v1/extensions/list/development [GET]
//	@returns []extension.Extension
func (h *Handler) HandleListDevelopmentModeExtensions(c echo.Context) error {
	extensions := h.repository.ListDevelopmentModeExtensions()
	return httpx.Data(c, extensions)
}

// HandleGetAllExtensions
//
//	@summary returns all loaded and invalid extensions.
//	@route /api/v1/extensions/all [POST]
//	@returns extension_repo.AllExtensions
func (h *Handler) HandleGetAllExtensions(c echo.Context) error {
	type body struct {
		WithUpdates bool `json:"withUpdates"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if h.ports.ManageExtensionsDisabled() {
		b.WithUpdates = false
	}

	extensions := h.repository.GetAllExtensions(b.WithUpdates)
	return httpx.Data(c, extensions)
}

// HandleGetExtensionUpdateData
//
//	@summary returns the update data that were found for the extensions.
//	@route /api/v1/extensions/updates [GET]
//	@returns []extension_repo.UpdateData
func (h *Handler) HandleGetExtensionUpdateData(c echo.Context) error {
	return httpx.Data(c, h.repository.GetUpdateData())
}

// HandleListMangaProviderExtensions
//
//	@summary returns the installed manga providers.
//	@route /api/v1/extensions/list/manga-provider [GET]
//	@returns []extension_repo.MangaProviderExtensionItem
func (h *Handler) HandleListMangaProviderExtensions(c echo.Context) error {
	extensions := h.repository.ListMangaProviderExtensions()
	return httpx.Data(c, extensions)
}

// HandleListOnlinestreamProviderExtensions
//
//	@summary returns the installed online streaming providers.
//	@route /api/v1/extensions/list/onlinestream-provider [GET]
//	@returns []extension_repo.OnlinestreamProviderExtensionItem
func (h *Handler) HandleListOnlinestreamProviderExtensions(c echo.Context) error {
	extensions := h.repository.ListOnlinestreamProviderExtensions()
	return httpx.Data(c, extensions)
}

// HandleListAnimeTorrentProviderExtensions
//
//	@summary returns the installed torrent providers.
//	@route /api/v1/extensions/list/anime-torrent-provider [GET]
//	@returns []extension_repo.AnimeTorrentProviderExtensionItem
func (h *Handler) HandleListAnimeTorrentProviderExtensions(c echo.Context) error {
	extensions := h.repository.ListAnimeTorrentProviderExtensions()
	return httpx.Data(c, extensions)
}

// HandleListAnimeEntryEpisodeTabExtensions
//
//	@summary returns the installed plugins that registered an anime entry episode tab.
//	@route /api/v1/extensions/list/anime-entry-episode-tabs [GET]
//	@returns []extension_repo.PluginEpisodeTabExtensionItem
func (h *Handler) HandleListAnimeEntryEpisodeTabExtensions(c echo.Context) error {
	extensions := h.repository.ListAnimeEntryEpisodeTabExtensions()
	return httpx.Data(c, extensions)
}

// HandleListCustomSourceExtensions
//
//	@summary returns the installed torrent providers.
//	@route /api/v1/extensions/list/custom-source [GET]
//	@returns []extension_repo.CustomSourceExtensionItem
func (h *Handler) HandleListCustomSourceExtensions(c echo.Context) error {
	extensions := h.repository.ListCustomSourceExtensions()
	return httpx.Data(c, extensions)
}

// HandleGetPluginSettings
//
//	@summary returns the plugin settings.
//	@route /api/v1/extensions/plugin-settings [GET]
//	@returns extension_repo.StoredPluginSettingsData
func (h *Handler) HandleGetPluginSettings(c echo.Context) error {
	settings := h.repository.GetPluginSettings()
	return httpx.Data(c, settings)
}

// HandleSetPluginSettingsPinnedTrays
//
//	@summary sets the pinned trays in the plugin settings.
//	@route /api/v1/extensions/plugin-settings/pinned-trays [POST]
//	@returns bool
func (h *Handler) HandleSetPluginSettingsPinnedTrays(c echo.Context) error {
	type body struct {
		PinnedTrayPluginIds []string `json:"pinnedTrayPluginIds"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	h.repository.SetPluginSettingsPinnedTrays(b.PinnedTrayPluginIds)
	return httpx.Data(c, true)
}

type pluginGrantChallenge struct {
	code        string
	clientId    string
	extensionId string
	createdAt   time.Time
}

// grantChallengeTTL is how long a plugin permission challenge can be answered.
const grantChallengeTTL = 2 * time.Minute

// HandleGrantPluginPermissions
//
//	@summary grants the plugin permissions to the extension with the given ID.
//	@route /api/v1/extensions/plugin-permissions/grant [POST]
//	@returns bool
func (h *Handler) HandleGrantPluginPermissions(c echo.Context) error {
	type body struct {
		ID       string `json:"id"`
		ClientId string `json:"clientId"`
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	if err := h.ports.PrivilegedExtensionManagementGuard(c); err != nil {
		return err
	}

	contextClientId := h.ports.ContextClientID(c)
	if contextClientId == "" {
		return httpx.Error(c, fmt.Errorf("client session not found"))
	}

	// client requests a challenge code
	if !strings.HasPrefix(b.ClientId, "CODE:") {
		challengeID := util.RandomStringWithAlphabet(16, "abcdefghijklmnopqrstuvwxyz0123456789")
		randomCode := util.RandomStringWithAlphabet(32, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")

		h.grantChallengesMu.Lock()
		// Clean up expired challenges
		for k, ch := range h.grantChallenges {
			if time.Since(ch.createdAt) > grantChallengeTTL {
				delete(h.grantChallenges, k)
			}
		}
		h.grantChallenges[challengeID] = &pluginGrantChallenge{
			code:        randomCode,
			clientId:    contextClientId,
			extensionId: b.ID,
			createdAt:   time.Now(),
		}
		h.grantChallengesMu.Unlock()

		// Send challenge ID and code to the client via WebSocket
		// Format: {extensionId}$$${challengeID}:{code}
		h.wsEventManager.SendEventTo(contextClientId, "grant-plugin-permission-check", b.ID+"$$$"+challengeID+":"+randomCode)
		return httpx.Data(c, false)
	}

	// client responds with "CODE:{challengeID}:{code}"
	payload := strings.TrimPrefix(b.ClientId, "CODE:")
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return httpx.Error(c, fmt.Errorf("invalid verification format"))
	}
	challengeID := parts[0]
	submittedCode := parts[1]

	h.grantChallengesMu.Lock()
	challenge, exists := h.grantChallenges[challengeID]
	if exists {
		// delete immediately
		delete(h.grantChallenges, challengeID)
	}
	h.grantChallengesMu.Unlock()

	if !exists {
		return httpx.Error(c, fmt.Errorf("no pending verification found"))
	}

	if time.Since(challenge.createdAt) > grantChallengeTTL {
		return httpx.Error(c, fmt.Errorf("verification code expired"))
	}

	if challenge.code != submittedCode {
		return httpx.Error(c, fmt.Errorf("invalid verification code"))
	}

	if challenge.clientId != contextClientId {
		return httpx.Error(c, fmt.Errorf("verification code does not belong to this client session"))
	}

	// ensure the code was issued for this specific extension
	if challenge.extensionId != b.ID {
		return httpx.Error(c, fmt.Errorf("verification code does not match the requested extension"))
	}

	h.repository.GrantPluginPermissions(b.ID)
	return httpx.Data(c, true)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetExtensionUserConfig
//
//	@summary returns the user config definition and current values for the extension with the given ID.
//	@route /api/v1/extensions/user-config/{id} [GET]
//	@returns extension_repo.ExtensionUserConfig
func (h *Handler) HandleGetExtensionUserConfig(c echo.Context) error {
	id := c.Param("id")
	if id == "" {
		return httpx.Error(c, fmt.Errorf("id is required"))
	}
	config := h.repository.GetExtensionUserConfig(id)
	return httpx.Data(c, config)
}

// HandleSaveExtensionUserConfig
//
//	@summary saves the user config for the extension with the given ID and reloads it.
//	@route /api/v1/extensions/user-config [POST]
//	@returns bool
func (h *Handler) HandleSaveExtensionUserConfig(c echo.Context) error {
	type body struct {
		ID      string            `json:"id"`      // The extension ID
		Version int               `json:"version"` // The current extension user config definition version
		Values  map[string]string `json:"values"`  // The values
	}

	var b body
	if err := c.Bind(&b); err != nil {
		return httpx.Error(c, err)
	}

	config := &extension.SavedUserConfig{
		Version: b.Version,
		Values:  b.Values,
	}

	err := h.repository.SaveExtensionUserConfig(b.ID, config)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, true)
}

//////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////////

// HandleGetMarketplaceExtensions
//
//	@summary returns the marketplace extensions.
//	@route /api/v1/extensions/marketplace [GET]
//	@returns []extension.Extension
func (h *Handler) HandleGetMarketplaceExtensions(c echo.Context) error {
	encodedMarketplaceUrl := c.QueryParam("marketplace")
	marketplaceUrl := ""

	if encodedMarketplaceUrl != "" {
		marketplaceUrl, _ = url.PathUnescape(encodedMarketplaceUrl)
	}

	if h.ports.ManageExtensionsDisabled() {
		marketplaceUrl = ""
	}

	targetMarketplaceUrl := marketplaceUrl
	if targetMarketplaceUrl == "" {
		targetMarketplaceUrl = constants.DefaultExtensionMarketplaceURL
	}
	if err := security.ValidateOutboundUrl(targetMarketplaceUrl); err != nil {
		return httpx.StatusError(c, echo.ErrForbidden.Code, err)
	}

	extensions, err := h.repository.GetMarketplaceExtensions(marketplaceUrl)
	if err != nil {
		return httpx.Error(c, err)
	}

	return httpx.Data(c, extensions)
}
