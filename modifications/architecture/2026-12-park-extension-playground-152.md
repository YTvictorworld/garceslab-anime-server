# The extension playground is parked (#152)

Date: 2026-12
Files: `internal/parked/extensionplayground/`, `internal/extension_playground/` (removed), `internal/handlers/extensions.go`, `internal/handlers/routes.go`, `internal/core/app.go`, `internal/host/parked.go`, `codegen/internal/generate_handlers.go`, `codegen/internal/type_prefixes.go`, `codegen/generated/`, `seanime-web/src/api/generated/`, `seanime-web/src/app/(main)/extensions/_containers/extension-list.tsx`, `seanime-web/src/app/(main)/extensions/playground/_containers/extension-playground.tsx`, `docs/architecture/overview.md`, `docs/development/codegen.md`

## 2026-12 (refactor step S-16a, #152)

The web's extension playground (an editor to run the code of a provider extension being written)
can't run code any more; its menu entry and Run button show "Coming soon". Installed extensions
and plugins keep working.

- **Removed** (Seanime code, kept under the git tag `before-parking`): `internal/extension_playground`
  and `core.App.ExtensionPlaygroundRepository`; the handler left `internal/handlers/extensions.go`.
- **`internal/parked/extensionplayground`** (the skeleton, see its `README.md`): `contracts/` keeps
  `RunPlaygroundCodeParams` and `RunPlaygroundCodeResponse` with the same names and JSON and a
  `Playground` interface; `module.go` is the switched-off implementation (`ErrParked`) that
  `internal/host` lists; `webapi/extensions.go` keeps `POST /api/v1/extensions/playground/run`,
  which answers `501` with code `feature_parked`.
- **Codegen** (`generate_handlers.go`, Seanime code): a parked feature's `webapi/` may reuse the file
  name of a legacy route file on purpose, so its routes stay in that web group
  (`API_ENDPOINTS.EXTENSIONS.RunExtensionPlaygroundCode`); test
  `TestGenerateHandlers_ParkedWebapiJoinsALegacyGroup`. A parked row of `moduleTypePrefixes` may
  have an empty prefix when the old package had none. The generated TypeScript types don't change;
  the endpoint moves to the end of its group in `endpoints.ts`, `hooks_template.ts` and
  `endpoint.types.ts`, and the two types to a new section of `types.ts`.
- **Web** (Seanime code): the Playground menu entry is disabled and says "coming soon"; the Run
  button is disabled with the "Coming soon" tooltip.
