package extension_repo

// Characterization of the plugin API (refactor step S-18b, part (b), which moves the plugin API
// into the extensions module): what a plugin sees in JavaScript, recorded on main before the move
// and expected unchanged after it. Rewrite the golden files only on purpose:
//
//	go test ./internal/modules/extensions/application/extensionrepo -run Characterization -update-golden

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"seanime/internal/database/models"
	"seanime/internal/hook"
	"seanime/internal/modules/catalog/contracts/anilist"
	"seanime/internal/modules/catalog/contracts/platform"
	extension "seanime/internal/modules/extensions/contracts"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update-golden", false, "rewrite the golden files of the characterization tests")

func checkPluginGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o644))
		return
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file; run with -update-golden once on purpose")
	require.Equal(t, string(want), string(got))
}

// allPluginScopes are every permission scope a plugin can ask for.
var allPluginScopes = []extension.PluginPermissionScope{
	extension.PluginPermissionStorage,
	extension.PluginPermissionDatabase,
	extension.PluginPermissionPlayback,
	extension.PluginPermissionDebrid,
	extension.PluginPermissionAnilist,
	extension.PluginPermissionAnilistToken,
	extension.PluginPermissionCustomClient,
	extension.PluginPermissionSystem,
	extension.PluginPermissionCron,
	extension.PluginPermissionNotification,
	extension.PluginPermissionDiscord,
	extension.PluginPermissionTorrentClient,
	extension.PluginPermissionAuth,
	extension.PluginPermissionExtensions,
	extension.PluginPermissionSettings,
}

// pluginShapeJS returns a JavaScript expression for an object with two functions: shape describes
// a value as JSON (the type of each value and, for objects, the shape of each key, sorted, down to
// a depth), globals the shape of every global except those of a plain goja runtime (builtin, a
// JSON list). Hooks and UI callbacks run in other runtimes than the code that registers them, so
// each callback evaluates it itself.
func pluginShapeJS(builtin string) string {
	return `(function () {
	var builtin = ` + builtin + `
	function shape(v, depth, seen) {
		if (v === null) return "null"
		var t = typeof v
		if (t !== "object") return t
		if (Array.isArray(v)) return "array"
		if (depth <= 0) return "object"
		if (seen.indexOf(v) >= 0) return "<cycle>"
		seen.push(v)
		var out = {}
		Object.keys(v).sort().forEach(function (k) {
			var child
			try { child = v[k] } catch (e) { out[k] = "<throws>"; return }
			out[k] = shape(child, depth - 1, seen)
		})
		seen.pop()
		return out
	}
	function globals() {
		var out = {}
		Object.getOwnPropertyNames(globalThis).sort().forEach(function (k) {
			if (builtin.indexOf(k) >= 0 || k.indexOf("__") === 0 || k === "init") return
			var child
			try { child = globalThis[k] } catch (e) { out[k] = "<throws>"; return }
			out[k] = shape(child, 3, [])
		})
		return out
	}
	return { shape: shape, globals: globals }
})()`
}

// builtinGlobalsJSON is the JSON list of the globals of a plain goja runtime.
func builtinGlobalsJSON(t *testing.T) string {
	t.Helper()
	vm := goja.New()
	v, err := vm.RunString(`JSON.stringify(Object.getOwnPropertyNames(globalThis))`)
	require.NoError(t, err)
	return v.String()
}

// prettyJSON re-indents a JSON document with sorted keys.
func prettyJSON(t *testing.T, raw string) []byte {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal([]byte(raw), &v), raw)
	out, err := json.MarshalIndent(v, "", "  ")
	require.NoError(t, err)
	return append(out, '\n')
}

// TestCharacterizationPluginAPISurface records every global and every context object a plugin
// with all permissions sees: in its loader (init), in its UI ($ui.register, with ctx) and in the
// runtime that runs its hooks.
func TestCharacterizationPluginAPISurface(t *testing.T) {
	builtin := builtinGlobalsJSON(t)
	opts := DefaultTestPluginOptions()
	opts.ID = "surface-plugin"
	opts.Permissions = extension.PluginPermissions{
		Scopes: allPluginScopes,
		Allow:  extension.PluginAllowlist{ReadPaths: []string{"$TEMP/*"}, WritePaths: []string{"$TEMP/*"}},
	}
	lib := pluginShapeJS(builtin)
	opts.Payload = `
	function init() {
		// The loader has no $store: the test reads this global once init has returned.
		globalThis.__loaderSurface = JSON.stringify(` + lib + `.globals())
		$app.onGetAnime((e) => {
			const lib = ` + lib + `
			$store.set("hook", JSON.stringify(lib.globals()))
			e.next()
		})
		$ui.register((ctx) => {
			const lib = ` + lib + `
			$store.set("ui", JSON.stringify(lib.globals()))
			$store.set("ctx", JSON.stringify(lib.shape(ctx, 3, [])))
		})
	}
	`
	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)

	title := "Surface"
	require.NoError(t, hook.GlobalHookManager.OnGetAnime().Trigger(&platform.GetAnimeEvent{
		Anime: &anilist.BaseAnime{ID: 1, Title: &anilist.BaseAnime_Title{English: &title}},
	}))

	require.Eventually(t, func() bool {
		return p.store.Has("ui") && p.store.Has("ctx") && p.store.Has("hook")
	}, 5*time.Second, 10*time.Millisecond)

	var out strings.Builder
	for _, key := range []string{"loader", "ui", "ctx", "hook"} {
		var raw string
		var ok bool
		if key == "loader" {
			raw, ok = p.loader.Get("__loaderSurface").Export().(string)
		} else {
			raw, ok = p.store.Get(key).(string)
		}
		require.True(t, ok, key)
		out.WriteString("== " + key + "\n")
		out.Write(prettyJSON(t, raw))
	}
	checkPluginGolden(t, "plugin_api_surface.golden", []byte(out.String()))
}

// trayComponentNames are the component constructors of a tray (and of webviews and modals).
var trayComponentNames = []string{
	"div", "flex", "stack", "text", "button", "anchor", "input", "radioGroup", "switch", "checkbox",
	"select", "css", "tooltip", "modal", "dropdownMenu", "dropdownMenuItem", "dropdownMenuSeparator",
	"dropdownMenuLabel", "popover", "a", "p", "alert", "tabs", "tabsList", "tabsTrigger",
	"tabsContent", "badge", "span", "img",
}

// TestCharacterizationPluginUIComponents records what each tray component constructor returns
// (its type and props with the defaults) or throws, called with nothing, with a shorthand string,
// with an unknown prop and with a wrong type for common props.
func TestCharacterizationPluginUIComponents(t *testing.T) {
	names, err := json.Marshal(trayComponentNames)
	require.NoError(t, err)
	opts := DefaultTestPluginOptions()
	opts.ID = "components-plugin"
	opts.SetupHooks = false
	opts.Payload = `
	function init() {
		$ui.register((ctx) => {
			const tray = ctx.newTray({ iconUrl: "https://example.com/icon.png", withContent: true })
			const calls = {
				"()": () => [],
				"('x')": () => ["x"],
				"({unknown: 1})": () => [{ unknown: 1 }],
				"({style: 1})": () => [{ style: 1 }],
				"({className: 1})": () => [{ className: 1 }],
				"({label: 1})": () => [{ label: 1 }],
				"({items: 'x'})": () => [{ items: "x" }],
			}
			const out = {}
			for (const name of ` + string(names) + `) {
				out[name] = {}
				for (const call of Object.keys(calls)) {
					try {
						// A Go struct: copy it to drop its random id.
						const c = JSON.parse(JSON.stringify(tray[name].apply(null, calls[call]())))
						delete c.id
						out[name][call] = c
					} catch (e) {
						out[name][call] = "throws: " + (e && e.message ? e.message : String(e))
					}
				}
			}
			$store.set("components", JSON.stringify(out))
		})
	}
	`
	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)

	require.Eventually(t, func() bool { return p.store.Has("components") }, 5*time.Second, 10*time.Millisecond)
	raw, ok := p.store.Get("components").(string)
	require.True(t, ok)
	checkPluginGolden(t, "plugin_ui_components.golden", prettyJSON(t, raw))
}

// TestCharacterizationPluginStorageRows records the plugin_data row a plugin's $storage writes,
// and that removing the plugin's data (what uninstalling a plugin does) deletes it.
func TestCharacterizationPluginStorageRows(t *testing.T) {
	opts := DefaultTestPluginOptions()
	opts.ID = "storage-rows-plugin"
	opts.SetupHooks = false
	opts.Permissions = extension.PluginPermissions{Scopes: []extension.PluginPermissionScope{extension.PluginPermissionStorage}}
	opts.Payload = `
	function init() {
		$ui.register(() => {
			$storage.set("a", 1)
			$storage.set("b.c", "d")
			$store.set("has", $storage.has("b.c"))
			$store.set("missing", $storage.get("nope") === undefined)
			$store.set("keys", JSON.stringify($storage.keys().sort()))
		})
	}
	`
	env := newPluginCharacterizationEnv(t)
	opts.Database = env.database
	p, _, _, _, _, err := InitTestPlugin(t, opts)
	require.NoError(t, err)
	t.Cleanup(p.ClearInterrupt)
	require.Eventually(t, func() bool { return p.store.Has("keys") }, 5*time.Second, 10*time.Millisecond)

	var rows []models.PluginData
	require.NoError(t, env.database.Gorm().Find(&rows).Error)
	var lines []string
	for _, r := range rows {
		lines = append(lines, r.PluginID+" "+string(r.Data))
	}
	sort.Strings(lines)
	got := "keys " + p.store.Get("keys").(string) + "\n"
	got += "has " + jsonString(t, p.store.Get("has")) + "\n"
	got += "missing " + jsonString(t, p.store.Get("missing")) + "\n"
	got += "rows " + strings.Join(lines, "\n") + "\n"

	env.dropPluginData(p, opts.ID)
	var count int64
	require.NoError(t, env.database.Gorm().Model(&models.PluginData{}).Count(&count).Error)
	got += "rows after removing the plugin's data " + jsonString(t, count) + "\n"
	checkPluginGolden(t, "plugin_storage_rows.golden", []byte(got))
}

func jsonString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
