// Package hook is the plugin hooks: the hook manager (Manager, one hook per event plugins can
// listen to: $app.onGetAnime(...)…), the hook type with its handlers (Bind, Unbind, Trigger) and
// TriggerHook. The extensions module creates the server's manager and core passes it to
// everything that triggers a hook (refactor step S-18b (d)).
//
// Garceslab Anime (S-18b (e)): it was the legacy package internal/hook. It lives in the
// extensions module's contracts because other modules (playback, releases, library) and legacy
// code trigger hooks, and contracts is the only part of a module they may import. Its package
// name and its TypeScript names (no prefix) didn't change. hooktest records the hooks a manager
// runs, for characterization tests.
package hook
