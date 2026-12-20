// Package gojautil is what the JavaScript runtime, its bindings, the extension repository and the
// plugin API share to run code on goja runtimes safely: the Scheduler that owns a runtime (the
// plugin UI's), the RuntimeQueue of a runtime owned through its lock, the locks themselves
// (RuntimeLocks), $await and the promise helpers, and the mutable bindings.
//
// Garceslab Anime (refactor step S-18b (e)): it was the legacy package internal/util/goja. It moved
// into the extensions module without its package variable: the per-runtime lock registry is a
// RuntimeLocks that the runtime manager owns (goja_runtime.Manager.RuntimeLock) and whose locks it
// passes to the bindings (BindFetch, BindChromeDP). Its package name didn't change; it has no
// TypeScript types.
package gojautil
