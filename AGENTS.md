# Spoolman Connect: contributor instructions

## Start with the task

- Keep changes small and complete. For a bug, establish actual behavior, expected behavior and a reproduction or a failing test. Don't ask for a project recap if the task is clear.
- Open the relevant files and tests below first. Expand only if the behavior crosses boundaries. Use [README](README.md) for user workflows and [CHANGELOG](CHANGELOG.md) for release history; skip demo media, build output, full SDK sources and unrelated logs by default.
- Edit the repo rather than pasting whole files into chat. Report the result, changed files, tests run and any unverified behavior.

| Task | Start with |
| --- | --- |
| Counter, spool switch or usage booking | [tracking.go](internal/extension/tracking.go), [tracking_test.go](internal/extension/tracking_test.go); then [store.go](internal/extension/store.go) and [spoolman.go](internal/extension/spoolman.go) if persistence or Spoolman writes are involved |
| Assignment, inventory edits or permissions | [routes.go](internal/extension/routes.go), [tracking_test.go](internal/extension/tracking_test.go), [openapi.json](openapi.json) |
| Print confirmation or filament estimates | [ui/print.js](ui/print.js), [ui/filament.js](ui/filament.js), [ui/Preflight.svelte](ui/Preflight.svelte) and their matching tests |
| Extension UI, cards or translations | [ui/index.js](ui/index.js), [ui/Page.svelte](ui/Page.svelte), [ui/PrinterCard.svelte](ui/PrinterCard.svelte), [ui/locales](ui/locales); keep English and German aligned |
| Host integration or packaging | [main.go](main.go), [extension startup](internal/extension/run.go), [module.yaml](module.yaml), [GitHub release workflow](.github/workflows/github-release.yml) |

## Protect inventory and print behavior

- Keep assignments and extrusion baselines separate by printer and reported tool or MMU slot. Keep measured Spoolman usage in millimetres; don't substitute G-code weight estimates for measured usage.
- Preserve counter reset, spool-tag and job-boundary handling. When attribution is unclear, keep usage for review rather than guessing. A paused spool switch with a continuous counter must split usage between old and new rolls. Don't apply samples from an outdated Spoolman configuration or accept stale assignment changes.
- Spoolman debits are not idempotent. Persist debit intent and the new baseline before sending a debit. Leave uncertain debits for review; never automatically replay them. Preserve assignment history across upgrades and don't archive assigned spools or spools with unresolved debits.
- Preserve the host permission checks and the distinct print paths: server-storage preflight is advisory, plain printer starts don't run this confirmation, and only the extension's printer-file action owns its spool confirmation. Use mocks or fixtures for tests, not live inventory or printers.

## Test and release

- Capture screenshots and demos for GitHub, GitHub Pages and the Prusa Marketplace with the English UI and English sample data. Use the version being documented and check all published image links.

- Backend: `node scripts/setup-sdk.mjs`, then `go test ./...`. The setup script verifies the pinned Prusa SDK in `.core`.
- UI logic: `node --test ui/print.test.mjs ui/filament.test.mjs`. For bundle changes: `npm ci --prefix ui`, then `npm run build --prefix ui`.
- Test the changed behavior first; run the applicable broader suite before release. Note any hardware or installed-host checks you did not run.
- A docs-only change doesn't need a version bump. Don't change `module.yaml` or dispatch release workflows unless releasing is requested: the GitHub release pipeline can submit the tagged package to the Prusa Marketplace.
