package plugin

import (
	"errors"
	"reflect"
	"seanime/internal/database/models"
	goja_bindings "seanime/internal/modules/extensions/application/gojabindings"
	gojautil "seanime/internal/modules/extensions/application/gojautil"
	"seanime/internal/modules/extensions/application/plugin/prompt"
	extension "seanime/internal/modules/extensions/contracts"
	"seanime/internal/util/result"
	"sort"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/goccy/go-json"
	"github.com/rs/zerolog"
)

const (
	appSettingsMediastreamRoot   = "mediastream"
	appSettingsTorrentstreamRoot = "torrentstream"
	appSettingsDebridRoot        = "debrid"
)

type appSettingsBundle struct {
	Settings      *models.Settings
	Mediastream   *models.MediastreamSettings
	Torrentstream *models.TorrentstreamSettings
	Debrid        *models.DebridSettings
}

type appSettingsChanges struct {
	base          bool
	mediastream   bool
	torrentstream bool
	debrid        bool
}

func (o appSettingsChanges) hasChanges() bool {
	return o.base || o.mediastream || o.torrentstream || o.debrid
}

func (o *appSettingsChanges) markKey(key string) {
	switch strings.TrimSpace(key) {
	case appSettingsMediastreamRoot:
		o.mediastream = true
	case appSettingsTorrentstreamRoot:
		o.torrentstream = true
	case appSettingsDebridRoot:
		o.debrid = true
	case "":
		return
	default:
		o.base = true
	}
}

func changesForPath(path string) (ret appSettingsChanges) {
	parts := splitPath(path)
	if len(parts) == 0 {
		return ret
	}
	ret.markKey(parts[0])
	return ret
}

func changesForMap(in map[string]interface{}) (ret appSettingsChanges) {
	for key := range in {
		ret.markKey(key)
	}
	return ret
}

func (a *AppContextImpl) bindSettingsObj(vm *goja.Runtime, ext *extension.Extension, scheduler *gojautil.Scheduler) *goja.Object {
	settingsObj := vm.NewObject()
	cache := newPromptCache()

	_ = settingsObj.Set("get", func(call goja.FunctionCall) goja.Value {
		path := ""
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Argument(0)) && !goja.IsNull(call.Argument(0)) {
			path = call.Argument(0).String()
		}

		hasFallback := false
		var fallback interface{}
		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) {
			hasFallback = true
			fallback = call.Argument(1).Export()
		}

		detail := "All settings"
		path = strings.TrimSpace(path)
		message := "Allow \"" + ext.Name + "\" to view your app settings?"
		if path != "" {
			detail = "Setting: \"" + path + "\""
			message = "Allow \"" + ext.Name + "\" to view \"" + path + "\"?"
		}

		return a.settingsAction(vm, scheduler, ext, prompt.Options{
			Kind:     "settings",
			Action:   "view \"" + detail + "\"",
			Resource: detail,
			Message:  message,
			Details:  []string{path},
			Cache:    cache,
			CacheKey: settingsCacheKey("view", path),
		}, func() (interface{}, error) {
			base, err := a.getSettingsMap()
			if err != nil {
				return nil, err
			}
			if path == "" {
				return base, nil
			}
			value, found := getPath(base, path)
			if !found && hasFallback {
				return fallback, nil
			}
			return value, nil
		})
	})

	_ = settingsObj.Set("set", func(call goja.FunctionCall) goja.Value {
		if len(call.Arguments) == 0 || goja.IsUndefined(call.Argument(0)) || goja.IsNull(call.Argument(0)) {
			return rejectNow(vm, errors.New("settings value is required"))
		}

		if len(call.Arguments) > 1 && !goja.IsUndefined(call.Argument(1)) && !goja.IsNull(call.Argument(1)) {
			path := call.Argument(0).String()
			value := call.Argument(1).Export()
			if strings.TrimSpace(path) == "" {
				return rejectNow(vm, errors.New("settings path is empty"))
			}
			if err := checkSettingPath(path, value); err != nil {
				return rejectNow(vm, err)
			}

			details := []string{settingDetail(path, value)}
			pathInput := map[string]interface{}{}
			if err := setPath(pathInput, path, value); err == nil && (changesForPath(path).debrid || pathHoldsSecret(path)) {
				// One line per field, so a password or API key gets its own hidden line (#277, #288).
				details = settingDetails(settingPaths(pathInput), pathInput)
			}

			return a.settingsAction(vm, scheduler, ext, prompt.Options{
				Kind:       "settings",
				Action:     "edit \"" + path + "\"",
				Resource:   "Setting: \"" + path + "\"",
				Message:    "Allow \"" + ext.Name + "\" to edit \"" + path + "\"?",
				Details:    details,
				AllowLabel: "Allow",
				DenyLabel:  "Don't Allow",
				Cache:      promptCacheUnlessSecret(cache, pathInput),
				CacheKey:   settingsCacheKey("edit", details...),
			}, func() (interface{}, error) {
				bundle, base, err := a.getSettingsBundleAndMap()
				if err != nil {
					return nil, err
				}
				if err := setPath(base, path, value); err != nil {
					return nil, err
				}
				changes := changesForPath(path)
				next, err := mapToSettingsBundle(base, bundle, changes)
				if err != nil {
					return nil, err
				}
				return a.saveSettings(next, changes)
			})
		}

		currentBundle, currentMap, err := a.getSettingsBundleAndMap()
		if err != nil {
			return rejectNow(vm, err)
		}

		nextInput := make(map[string]interface{})
		if err := decodeValue(call.Argument(0), &nextInput); err != nil {
			return rejectNow(vm, err)
		}
		if err := checkSettingKeys(nextInput); err != nil {
			return rejectNow(vm, err)
		}

		changes := changesForMap(nextInput)
		nextBundle, err := mapToSettingsBundle(nextInput, currentBundle, changes)
		if err != nil {
			return rejectNow(vm, err)
		}
		nextMap, err := settingsBundleToMap(nextBundle)
		if err != nil {
			return rejectNow(vm, err)
		}

		details := settingDetails(withoutSecretFlags(diffAppSettingsPaths(currentMap, nextMap)), nextMap)
		// The settings' JSON never holds the debrid API key (#277) or the other passwords and API
		// keys (#288), so the diff can't show a new one or its removal: name them here, or the
		// prompt would say "no setting changes".
		if changes.debrid {
			details = append(details, debridKeyDetails(nextBundle.Debrid)...)
		}
		details = append(details, secretDetails(nextInput)...)
		if len(details) == 0 {
			details = []string{"no setting changes"}
		}

		return a.settingsAction(vm, scheduler, ext, prompt.Options{
			Kind:     "settings",
			Action:   "edit app settings",
			Resource: "App settings",
			Message:  "Allow \"" + ext.Name + "\" to edit these settings?",
			Details:  details,
			Cache:    promptCacheUnlessSecret(cache, nextInput),
			CacheKey: settingsCacheKey("edit", details...),
		}, func() (interface{}, error) {
			return a.saveSettings(nextBundle, changes)
		})
	})

	_ = settingsObj.Set("patch", func(patch map[string]interface{}) goja.Value {
		if err := checkSettingKeys(patch); err != nil {
			return rejectNow(vm, err)
		}
		details := settingDetails(settingPaths(patch), patch)
		if len(details) == 0 {
			details = []string{"app settings"}
		}

		return a.settingsAction(vm, scheduler, ext, prompt.Options{
			Kind:     "settings",
			Action:   "edit app settings",
			Resource: "App settings",
			Message:  "Allow \"" + ext.Name + "\" to edit these settings?",
			Details:  details,
			Cache:    promptCacheUnlessSecret(cache, patch),
			CacheKey: settingsCacheKey("edit", details...),
		}, func() (interface{}, error) {
			bundle, base, err := a.getSettingsBundleAndMap()
			if err != nil {
				return nil, err
			}

			merge(base, patch)
			changes := changesForMap(patch)
			next, err := mapToSettingsBundle(base, bundle, changes)
			if err != nil {
				return nil, err
			}
			return a.saveSettings(next, changes)
		})
	})

	return settingsObj
}

const maxSettingValueLen = 120

const (
	debridApiKeyPath      = appSettingsDebridRoot + ".apiKey"
	debridClearApiKeyPath = appSettingsDebridRoot + ".clearApiKey"
	debridNewKeyDetail    = debridApiKeyPath + " = (new key, hidden)"
	debridRemoveKeyDetail = debridApiKeyPath + " = (will be removed)"
)

func settingDetail(path string, value interface{}) string {
	// Compared ignoring case and spaces, as the settings are decoded (a second layer behind
	// checkSettingKeys).
	normalized := strings.Join(splitPath(path), ".")
	switch {
	case strings.EqualFold(normalized, debridApiKeyPath): // the key itself is never shown (#277)
		if key, _ := value.(string); key != "" {
			return debridNewKeyDetail
		}
		return debridApiKeyPath + " = (empty: the saved key is kept)"
	case strings.EqualFold(normalized, debridClearApiKeyPath):
		if on, _ := value.(bool); on {
			return debridRemoveKeyDetail
		}
	}
	if isUnderPath(normalized, debridApiKeyPath) { // a value that isn't a string: never shown
		return debridNewKeyDetail
	}
	for _, secret := range models.SecretSettings { // never shown either (#288)
		switch {
		case strings.EqualFold(normalized, secret.Path):
			if !isEmptySecretValue(value) {
				return secretNewValueDetail(secret)
			}
			return secret.Path + " = (empty: the saved value is kept)"
		case isUnderPath(normalized, secret.Path): // inside a value that isn't a string
			return secretNewValueDetail(secret)
		case strings.EqualFold(normalized, secret.ClearPath):
			if on, _ := value.(bool); on {
				return secretRemoveDetail(secret)
			}
		}
	}
	return strings.TrimSpace(path) + " = " + settingValueStr(value)
}

// isUnderPath is true when path is strictly inside parent, ignoring case.
func isUnderPath(path, parent string) bool {
	return strings.HasPrefix(strings.ToLower(path), strings.ToLower(parent)+".")
}

func secretNewValueDetail(secret models.SecretSetting) string {
	return secret.Path + " = (new value, hidden)"
}

func secretRemoveDetail(secret models.SecretSetting) string {
	return secret.Path + " = (will be removed)"
}

// isEmptySecretValue is true for a value that keeps the stored secret: nothing or an empty string.
// Any other value (even one that isn't a string) is a new secret and never shown.
func isEmptySecretValue(value interface{}) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return v == ""
	}
	return false
}

// secretDetails names, without the values, what a plugin's settings input (from the root) does to
// the stored passwords and API keys of the app settings: a new value or a removal, one line each.
func secretDetails(input map[string]interface{}) []string {
	var ret []string
	for _, secret := range models.SecretSettings {
		if on, _ := getPathFold(input, secret.ClearPath); on == true {
			ret = append(ret, secretRemoveDetail(secret))
			continue
		}
		if value, found := getPathFold(input, secret.Path); found && !isEmptySecretValue(value) {
			ret = append(ret, secretNewValueDetail(secret))
		}
	}
	return ret
}

// withoutSecretFlags drops the ...Configured paths from a diff: the server computes them, a plugin
// can't change them, and a new or removed secret has its own line (secretDetails).
func withoutSecretFlags(paths []string) []string {
	ret := paths[:0:0]
	for _, path := range paths {
		skip := strings.EqualFold(path, appSettingsDebridRoot+".apiKeyConfigured")
		for _, secret := range models.SecretSettings {
			skip = skip || strings.EqualFold(path, secret.ConfiguredPath)
		}
		if !skip {
			ret = append(ret, path)
		}
	}
	return ret
}

// pathHoldsSecret is true when a write by path can set a password or API key of the app
// settings: the path is the secret's own, or one of its parents (a whole section).
func pathHoldsSecret(path string) bool {
	normalized := strings.ToLower(strings.Join(splitPath(path), ".")) + "."
	for _, secret := range models.SecretSettings {
		for _, p := range []string{secret.Path, secret.ClearPath} {
			if strings.HasPrefix(strings.ToLower(p)+".", normalized) {
				return true
			}
		}
	}
	return false
}

// getPathFold is getPath with every key compared ignoring case (a second layer behind
// checkSettingKeys, as the settings are decoded).
func getPathFold(settings map[string]interface{}, path string) (interface{}, bool) {
	var curr interface{} = settings
	for _, part := range splitPath(path) {
		currMap, ok := curr.(map[string]interface{})
		if !ok {
			return nil, false
		}
		found := false
		for key, value := range currMap {
			if strings.EqualFold(strings.TrimSpace(key), part) {
				curr, found = value, true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	return curr, true
}

// debridKeyDetails names, without the key, what a save of these debrid settings does to the
// stored API key: a new key, its removal, or nothing.
func debridKeyDetails(s *models.DebridSettings) []string {
	switch {
	case s == nil:
		return nil
	case s.ClearApiKey:
		return []string{debridRemoveKeyDetail}
	case s.ApiKey != "":
		return []string{debridNewKeyDetail}
	}
	return nil
}

// promptCacheUnlessSecret returns the prompt cache, or nil (ask every time) when the plugin's
// input sets or removes the debrid API key (#277) or another password or API key of the settings
// (#288): an "allow" must not let the plugin change one again without asking, even with the same
// prompt text.
func promptCacheUnlessSecret(cache *result.Cache[string, bool], input map[string]interface{}) *result.Cache[string, bool] {
	if len(secretDetails(input)) > 0 {
		return nil
	}
	// Keys compared ignoring case, as the settings are decoded (behind checkSettingKeys).
	for root, section := range input {
		debrid, ok := section.(map[string]interface{})
		if !ok || !strings.EqualFold(root, appSettingsDebridRoot) {
			continue
		}
		for key, value := range debrid {
			switch {
			case strings.EqualFold(key, "apiKey"):
				if k, _ := value.(string); k != "" {
					return nil
				}
			case strings.EqualFold(key, "clearApiKey"):
				if on, _ := value.(bool); on {
					return nil
				}
			}
		}
	}
	return cache
}

func settingDetails(paths []string, source map[string]interface{}) []string {
	ret := make([]string, 0, len(paths))
	for _, path := range paths {
		value, found := getPath(source, path)
		if !found {
			ret = append(ret, strings.TrimSpace(path)+" = (removed)")
			continue
		}
		ret = append(ret, settingDetail(path, value))
	}
	return ret
}

func settingValueStr(value interface{}) string {
	if value == nil {
		return "null"
	}

	var rendered string
	switch typed := value.(type) {
	case string:
		rendered = typed
		if strings.TrimSpace(rendered) == "" {
			return "(empty)"
		}
	default:
		bytes, err := json.Marshal(value)
		if err != nil {
			return "(unreadable value)"
		}
		rendered = string(bytes)
	}

	rendered = strings.Join(strings.Fields(rendered), " ")
	if len(rendered) > maxSettingValueLen {
		rendered = rendered[:maxSettingValueLen] + "…"
	}
	return rendered
}

func settingsCacheKey(action string, parts ...string) string {
	key := strings.Join(parts, "|")
	if key == "" {
		key = "all"
	}
	return promptKey("settings", action, key)
}

func (a *AppContextImpl) BindAppSettingsToContextObj(vm *goja.Runtime, obj *goja.Object, logger *zerolog.Logger, ext *extension.Extension, scheduler *gojautil.Scheduler) {
	_ = logger
	_ = obj.Set("appSettings", a.bindSettingsObj(vm, ext, scheduler))
}

func (a *AppContextImpl) settingsAction(vm *goja.Runtime, scheduler *gojautil.Scheduler, ext *extension.Extension, opts prompt.Options, run func() (interface{}, error)) goja.Value {
	promise, resolve, reject := vm.NewPromise()

	go func() {
		ret, err := interface{}(nil), a.ask(ext, opts)
		if err == nil {
			ret, err = run()
		}

		scheduler.ScheduleAsync(func() error {
			if err != nil {
				reject(goja_bindings.NewErrorString(vm, err.Error()))
				return nil
			}
			resolve(vm.ToValue(ret))
			return nil
		})
	}()

	return vm.ToValue(promise)
}

func (a *AppContextImpl) saveSettings(bundle *appSettingsBundle, changes appSettingsChanges) (map[string]interface{}, error) {
	if bundle == nil {
		return nil, errors.New("settings is nil")
	}

	database, ok := a.mods().database.Get()
	if !ok {
		return nil, errors.New("database not set")
	}

	now := time.Now()

	var (
		savedSettings      *models.Settings
		savedMediastream   *models.MediastreamSettings
		savedTorrentstream *models.TorrentstreamSettings
		savedDebrid        *models.DebridSettings
		err                error
	)

	if changes.base {
		if bundle.Settings == nil {
			return nil, errors.New("settings is nil")
		}
		bundle.Settings.BaseModel = models.BaseModel{ID: 1, UpdatedAt: now}
		savedSettings, err = database.UpsertSettings(bundle.Settings)
		if err != nil {
			return nil, err
		}
	}

	if changes.mediastream {
		if bundle.Mediastream == nil {
			bundle.Mediastream = &models.MediastreamSettings{}
		}
		bundle.Mediastream.BaseModel = models.BaseModel{ID: 1, UpdatedAt: now}
		savedMediastream, err = database.UpsertMediastreamSettings(bundle.Mediastream)
		if err != nil {
			return nil, err
		}
	}

	if changes.torrentstream {
		if bundle.Torrentstream == nil {
			bundle.Torrentstream = &models.TorrentstreamSettings{}
		}
		bundle.Torrentstream.BaseModel = models.BaseModel{ID: 1, UpdatedAt: now}
		savedTorrentstream, err = database.UpsertTorrentstreamSettings(bundle.Torrentstream)
		if err != nil {
			return nil, err
		}
	}

	if changes.debrid {
		if bundle.Debrid == nil {
			bundle.Debrid = &models.DebridSettings{}
		}
		bundle.Debrid.BaseModel = models.BaseModel{ID: 1, UpdatedAt: now}
		// The plugin never sees the API key (the settings map is JSON, see models.DebridSettings), so
		// an empty key keeps the stored one and only clearApiKey removes it (#277).
		savedDebrid, err = database.SaveDebridSettingsKeepingKey(bundle.Debrid)
		if err != nil {
			return nil, err
		}
	}

	actions := a.mods().settings // one snapshot for the callbacks below
	if savedSettings != nil && actions.OnSaved != nil {
		actions.OnSaved(savedSettings)
	}
	if savedMediastream != nil && actions.OnMediastreamSaved != nil {
		actions.OnMediastreamSaved(savedMediastream)
	}
	if savedTorrentstream != nil && actions.OnTorrentstreamSaved != nil {
		actions.OnTorrentstreamSaved(savedTorrentstream)
	}
	if savedDebrid != nil && actions.OnDebridSaved != nil {
		actions.OnDebridSaved(savedDebrid)
	}

	if !changes.hasChanges() {
		return settingsBundleToMap(bundle)
	}

	return a.getSettingsMap()
}

func (a *AppContextImpl) getSettingsBundle() (*appSettingsBundle, error) {
	database, ok := a.mods().database.Get()
	if !ok {
		return nil, errors.New("database not set")
	}

	settings, err := database.GetSettings()
	if err != nil {
		return nil, err
	}

	ret := &appSettingsBundle{Settings: settings}
	if mediastream, found := database.GetMediastreamSettings(); found {
		ret.Mediastream = mediastream
	}
	if torrentstream, found := database.GetTorrentstreamSettings(); found {
		ret.Torrentstream = torrentstream
	}
	if debrid, found := database.GetDebridSettings(); found {
		ret.Debrid = debrid
	}

	return ret, nil
}

func (a *AppContextImpl) getSettingsBundleAndMap() (*appSettingsBundle, map[string]interface{}, error) {
	bundle, err := a.getSettingsBundle()
	if err != nil {
		return nil, nil, err
	}

	base, err := settingsBundleToMap(bundle)
	if err != nil {
		return nil, nil, err
	}

	return bundle, base, nil

}

func (a *AppContextImpl) getSettingsMap() (map[string]interface{}, error) {
	_, base, err := a.getSettingsBundleAndMap()
	if err != nil {
		return nil, err
	}
	return base, nil
}

func toMap(in interface{}) (map[string]interface{}, error) {
	bytes, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}

	var ret map[string]interface{}
	if err := json.Unmarshal(bytes, &ret); err != nil {
		return nil, err
	}
	return ret, nil
}

func merge(dst map[string]interface{}, src map[string]interface{}) {
	for key, value := range src {
		srcMap, srcOk := value.(map[string]interface{})
		dstMap, dstOk := dst[key].(map[string]interface{})
		if srcOk && dstOk {
			merge(dstMap, srcMap)
			continue
		}
		dst[key] = value
	}
}

func getPath(settings map[string]interface{}, path string) (interface{}, bool) {
	parts := splitPath(path)
	if len(parts) == 0 {
		return settings, true
	}

	var curr interface{} = settings
	for _, part := range parts {
		currMap, ok := curr.(map[string]interface{})
		if !ok {
			return nil, false
		}
		curr, ok = currMap[part]
		if !ok {
			return nil, false
		}
	}

	return curr, true
}

func setPath(settings map[string]interface{}, path string, value interface{}) error {
	parts := splitPath(path)
	if len(parts) == 0 {
		return errors.New("settings path is empty")
	}

	curr := settings
	for _, part := range parts[:len(parts)-1] {
		next, ok := curr[part].(map[string]interface{})
		if !ok {
			next = map[string]interface{}{}
			curr[part] = next
		}
		curr = next
	}
	curr[parts[len(parts)-1]] = value
	return nil
}

func mapToSettings(in map[string]interface{}) (*models.Settings, error) {
	bytes, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}

	var ret models.Settings
	if err := json.Unmarshal(bytes, &ret); err != nil {
		return nil, err
	}
	return &ret, nil
}

func settingsBundleToMap(bundle *appSettingsBundle) (map[string]interface{}, error) {
	ret := map[string]interface{}{}
	if bundle != nil && bundle.Settings != nil {
		base, err := toMap(bundle.Settings)
		if err != nil {
			return nil, err
		}
		if base != nil {
			ret = base
		}
	}

	if bundle == nil {
		return ret, nil
	}

	if err := setSettingsSection(ret, appSettingsMediastreamRoot, bundle.Mediastream); err != nil {
		return nil, err
	}
	if err := setSettingsSection(ret, appSettingsTorrentstreamRoot, bundle.Torrentstream); err != nil {
		return nil, err
	}
	if err := setSettingsSection(ret, appSettingsDebridRoot, bundle.Debrid); err != nil {
		return nil, err
	}

	return ret, nil
}

func setSettingsSection(dst map[string]interface{}, key string, value interface{}) error {
	if value == nil {
		return nil
	}

	section, err := toMap(value)
	if err != nil {
		return err
	}
	stripSettingMetaKeys(section)
	dst[key] = section
	return nil
}

func stripSettingMetaKeys(in map[string]interface{}) {
	delete(in, "id")
	delete(in, "createdAt")
	delete(in, "updatedAt")
}

func mapToSettingsBundle(in map[string]interface{}, prev *appSettingsBundle, changes appSettingsChanges) (*appSettingsBundle, error) {
	base := make(map[string]interface{}, len(in))
	for key, value := range in {
		switch key {
		case appSettingsMediastreamRoot, appSettingsTorrentstreamRoot, appSettingsDebridRoot:
			continue
		default:
			base[key] = value
		}
	}

	settings, err := mapToSettings(base)
	if err != nil {
		return nil, err
	}

	var prevMediastream *models.MediastreamSettings
	var prevTorrentstream *models.TorrentstreamSettings
	var prevDebrid *models.DebridSettings
	if prev != nil {
		prevMediastream = prev.Mediastream
		prevTorrentstream = prev.Torrentstream
		prevDebrid = prev.Debrid
	}

	mediastream, err := decodeSettingsSection[models.MediastreamSettings](appSettingsMediastreamRoot, in[appSettingsMediastreamRoot], prevMediastream, changes.mediastream)
	if err != nil {
		return nil, err
	}
	torrentstream, err := decodeSettingsSection[models.TorrentstreamSettings](appSettingsTorrentstreamRoot, in[appSettingsTorrentstreamRoot], prevTorrentstream, changes.torrentstream)
	if err != nil {
		return nil, err
	}
	debrid, err := decodeSettingsSection[models.DebridSettings](appSettingsDebridRoot, in[appSettingsDebridRoot], prevDebrid, changes.debrid)
	if err != nil {
		return nil, err
	}

	return &appSettingsBundle{
		Settings:      settings,
		Mediastream:   mediastream,
		Torrentstream: torrentstream,
		Debrid:        debrid,
	}, nil
}

func decodeSettingsSection[T any](key string, raw interface{}, prev *T, changed bool) (*T, error) {
	if !changed {
		return prev, nil
	}
	if raw == nil {
		return new(T), nil
	}

	section, ok := raw.(map[string]interface{})
	if !ok {
		return nil, errors.New("settings section \"" + key + "\" should be an object")
	}

	bytes, err := json.Marshal(section)
	if err != nil {
		return nil, err
	}

	ret := new(T)
	if err := json.Unmarshal(bytes, ret); err != nil {
		return nil, err
	}

	return ret, nil
}

func decodeValue(value goja.Value, out interface{}) error {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return errors.New("value is empty")
	}

	bytes, err := json.Marshal(value.Export())
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, out)
}

func rejectNow(vm *goja.Runtime, err error) goja.Value {
	promise, _, reject := vm.NewPromise()
	reject(goja_bindings.NewErrorString(vm, err.Error()))
	return vm.ToValue(promise)
}

func settingPaths(patch map[string]interface{}) []string {
	ret := make([]string, 0)
	collectSettingPaths("", patch, &ret)
	sort.Strings(ret)
	return ret
}

func collectSettingPaths(prefix string, in map[string]interface{}, ret *[]string) {
	for key, value := range in {
		if prefix == "" && isSettingMetaKey(key) {
			continue
		}

		path := key
		if prefix != "" {
			path = prefix + "." + key
		}

		valueMap, ok := value.(map[string]interface{})
		if ok && len(valueMap) > 0 {
			collectSettingPaths(path, valueMap, ret)
			continue
		}

		*ret = append(*ret, path)
	}
}

func diffAppSettingsPaths(prev map[string]interface{}, next map[string]interface{}) []string {
	ret := make([]string, 0)
	diffMapPaths("", prev, next, &ret)
	sort.Strings(ret)
	return ret
}

func diffMapPaths(prefix string, prev map[string]interface{}, next map[string]interface{}, ret *[]string) {
	seen := make(map[string]struct{}, len(prev)+len(next))
	for key := range prev {
		seen[key] = struct{}{}
	}
	for key := range next {
		seen[key] = struct{}{}
	}

	for key := range seen {
		if prefix == "" && isSettingMetaKey(key) {
			continue
		}

		path := key
		if prefix != "" {
			path = prefix + "." + key
		}

		prevVal, prevFound := prev[key]
		nextVal, nextFound := next[key]
		prevMap, prevIsMap := prevVal.(map[string]interface{})
		nextMap, nextIsMap := nextVal.(map[string]interface{})
		if prevFound && nextFound && prevIsMap && nextIsMap {
			diffMapPaths(path, prevMap, nextMap, ret)
			continue
		}

		if !prevFound || !nextFound || !reflect.DeepEqual(prevVal, nextVal) {
			*ret = append(*ret, path)
		}
	}
}

func isSettingMetaKey(key string) bool {
	switch key {
	case "id", "createdAt", "updatedAt":
		return true
	default:
		return false
	}
}

func splitPath(path string) []string {
	parts := strings.Split(path, ".")
	ret := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			ret = append(ret, part)
		}
	}
	return ret
}
