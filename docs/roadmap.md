# Roadmap

SQLite remains the default database. PostgreSQL remains optional. The Jobs list,
job details, and OpenPrintTag nominal weight support shipped in v0.7.0.

## v0.8.0

- Organize the Go sources under `internal/` so the repository landing page is
  easier to browse. Keep the root entry point required by the Prusa Marketplace
  builder. Separate host wiring, configuration, and the Spoolman HTTP boundary.
- Keep filament sections distinct across detected `M600` changes. Wait for the
  contributor's first PR before changing tracking behavior. Evaluate assigning an
  unbooked section from the job details once section boundaries are reliable.
  See [issue #2](https://github.com/TomateMozzarella/spoolman-connect/issues/2).
- Measure RAM, CPU, database writes, and Spoolman requests on Linux and, if
  available, a Raspberry Pi. Cover large fleets, large spool inventories, long
  prints, and large backup exports and restores.
- Verify current Prusa Connect and Marketplace compatibility. Run functional,
  security, and regression checks, then prepare the source review, English
  changelog, screenshots, and demo GIF.

## v0.9.0 candidate scope

- Use the v0.8.0 measurements to prioritize RAM, CPU, database write load,
  and backup resource usage.
- Normalize duplicated JSON and relational fields where the data model benefits.
  Retire obsolete legacy JSON write paths while preserving imports from older
  installations and supported backups.
- Simplify API handlers and phase out deprecated endpoints after checking
  existing callers and upgrade compatibility.
- Evaluate batching Spoolman debits. Preserve accounting across aborted prints,
  spool switches, restarts, and uncertain responses.
- Treat corrections to confirmed deductions as separate work. A correction
  credits the original spool and debits the new spool, and its recovery path
  must account for either operation failing.
