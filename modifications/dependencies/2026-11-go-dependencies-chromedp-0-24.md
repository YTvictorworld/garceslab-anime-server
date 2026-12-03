# Go dependency updates and chromedp v0.24

Date: 2026-11
Files: `go.mod`, `go.sum`, `internal/goja/goja_bindings/chromedp.go`, `docs/development/dependencies.md`

## 2026-11 (Go dependency updates, chromedp v0.24)

- **Go dependencies:** the 28 minor/patch updates of Dependabot's `go-minor-patch` group
  (`go.mod`, `go.sum`), including `github.com/chromedp/chromedp` v0.16.0 -> v0.24.0 and
  `github.com/chromedp/cdproto` v0.160.8, whose Go API changed.
- **Extension `ChromeDP` bindings** (`internal/goja/goja_bindings/chromedp.go`): moved to
  chromedp v0.24's API (generic actions that return their value, `Do`, `Listen`, raw CDP calls
  through the action's target, events marshalled with cdproto's JSON options). The JS API that
  extensions use is unchanged. Tests: `chromedp_surface_test.go` (no browser),
  `chromedp_values_test.go` (real browser); the existing browser tests can run with
  `GARCESLAB_CHROMEDP_TESTS=1`, and three of them that had bugs in the test code (and an
  unconditional skip of the screenshot test) were fixed. See `docs/development/dependencies.md`.
