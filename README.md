# Spoolman Connect

See which spools are assigned to your printer tools, MMU slots, and INDX positions in Prusa Connect Local. Check filament before printing, track measured usage in Spoolman, and book unassigned usage by print. You can also edit your spool inventory directly in Connect.

**[Download the latest release](https://github.com/TomateMozzarella/spoolman-connect/releases/latest)**

## Demo

Find favorite spools, open spool details and adjust the remaining weight.

![Spoolman Connect demo showing inventory filters, spool details, and per-printer statistics](docs/assets/demo-overview-0.6.gif)

## Features

- **Printers and tools.** Switch between printers and see all reported tools of the selected printer at once. On INDX printers, the layout follows the positions reported by Prusa Connect.
- **Spool assignments.** Search for a spool right from a tool card, fill empty tools in sequence, and clear assignments individually or for a whole printer.
- **Inventory.** Filter by material, color, manufacturer, location, and assignment status. See each spool's remaining weight and where it is assigned.
- **Filament details.** View print temperatures, diameter, density, and other spools of the same filament when available in Spoolman.
- **Automatic usage tracking.** Record consumption regardless of how a print starts when a spool is assigned and the firmware reports a supported extrusion counter. The extension log records assignments and usage.
- **Filament check.** The print dialog for files on server storage compares the estimated filament use of each G-code tool with its spool's remaining weight. It flags missing assignments and insufficient filament so you can decide whether to proceed.
- **Print with Spoolman.** The printer file action shows spool assignments per tool and asks for confirmation if any assignment is missing or a booking needs review.
- **Unassigned usage.** On a tool card, choose a spool for each print's measured consumption. Older totals, loading or purging outside a job, and samples that cross an unclear job boundary are listed separately as usage without a roll assignment.
- **Filament sections.** A new **Replace filament** prompt starts a section for all tools. The latest available counter reading ends the old section and starts the new one. Select the replacement spool during the pause to include any extrusion already measured since the prompt. Otherwise the existing assignment continues. The printer can report the counter and prompt at different times, so the split is approximate. A prompt that clears before sampling can be missed.
- **Other manual spool changes.** Pause the print and choose **Change spool** on the tool card. Save the new assignment before extruding from the new roll. With a continuous extrusion counter, the extension books consumption up to the switch to the old spool and subsequent consumption to the new spool.
- **Review a print.** In **Jobs** or **Booking history**, each row shows a tool and each column shows a section. Totals count booked usage only. **No usage recorded** means there is no measurement to book. Where a length has no spool, select **Choose spool** and search by name, material or spool number. Selecting a spool books the displayed usage immediately.
- **Correct a spool.** In **Booking history** or the print details in **Jobs**, choose a different spool from the dropdown for the affected tool and section. The change takes effect immediately. Spoolman Connect returns the full measured length to the original spool and deducts it from the replacement. The loaded spool and extrusion counter stay unchanged. Only closed sections with a single confirmed or manually reviewed spool are eligible.
- **Inventory edits.** Users with permission to configure extensions can update a spool's location and remaining weight or archive a spool with no assignment or unresolved debit. Open the roll from the inventory table to make changes.
- **Printer cards.** See loaded spools per tool and open the spool picker by clicking a tool.
- **Interface.** A dedicated extension page and printer tab in English and German, with Prusa spool illustrations for light and dark themes.

## Screenshots

![Inventory table with favorites and color-coded fill levels](docs/assets/inventory-0.6.jpg)

[Inventory filter menu](docs/assets/inventory-filter-0.6.jpg) · [Mobile inventory cards](docs/assets/mobile-inventory-0.6.jpg) · [Mobile filters](docs/assets/mobile-filters-0.6.jpg)

<details>
<summary>See the other screens</summary>

### Booking history, statistics and settings

![Search bookings by print name](docs/assets/booking-history-0.6.jpg)
![Filament usage statistics](docs/assets/statistics-0.6.jpg)
![Settings dialog with topic tabs](docs/assets/settings-0.6.jpg)

[Help dialog](docs/assets/help-0.6.jpg) · [Weekly filament total card](docs/assets/weekly-total-0.6.jpg)
![Backup import preview and schedule](docs/assets/data-backup-0.6.jpg)
![Review an unresolved deduction](docs/assets/booking-review-0.6.jpg)
![Live extension log and export](docs/assets/live-log-0.6.jpg)

### Printer cards and filament check

![Color-coded printer cards](docs/assets/printer-cards-0.6.jpg)
![Filament check in the Storage print dialog](docs/assets/filament-check-0.6.jpg)

[Print with Spoolman confirmation](docs/assets/print-with-spoolman-0.6.jpg)

### Inventory editing, roll changes, and usage reconciliation

![Review spool and filament details](docs/assets/edit-spool-0.6.jpg)
![Choose a replacement roll before printing](docs/assets/roll-change-0.6.jpg)
![Book measured usage by print](docs/assets/unbooked-usage-0.6.jpg)

</details>

## Step-by-step demos

<details>
<summary>Change a roll during a paused print</summary>

![Compare the two print flows and choose a replacement roll](docs/assets/roll-change-0.6.gif)

</details>

<details>
<summary>Book usage for an unassigned print</summary>

![Open unbooked usage and select a spool for a print](docs/assets/unbooked-usage-0.6.gif)

</details>

<details>
<summary>Back up and restore your extension data</summary>

![Export, preview and restore extension data](docs/assets/backup-and-restore-0.6.gif)

</details>

<details>
<summary>Edit a spool in the inventory</summary>

![Open a spool and edit inventory details](docs/assets/inventory-edit-0.6.gif)

</details>

## Which print action should I use?

| Print path | Filament check before starting |
| --- | --- |
| **Storage → Print** for a file on the Prusa Connect server | Spoolman Connect shows estimated consumption and remaining weight for each reported G-code tool on the selected printer. Warnings are advisory. |
| **Print** for a file already on the printer, or a start from the printer itself | The print starts without a Spoolman confirmation. The device-file API does not provide per-tool weight estimates. |
| **Print with Spoolman** for a file already on the printer | By default, asks you to confirm the reported tool assignments. With **Confirm spool before print** disabled, it still asks when an assignment is missing or a booking needs review. |
| **Prusa Print Queue**, including automatic starts | The queue starts the print on its own. Spoolman Connect tracks the measured usage on the assigned spool. Usage without an assignment stays available for later booking. |

Usage tracking works independently of the print action. Assign the correct spool to each tool and keep Spoolman reachable from Prusa Connect Local. Tracking requires the printer firmware to report a supported extrusion counter. The extension shows the counter status on each tool card.

In the print dialog for server-stored files, material warnings and spool suggestions can be turned off independently in the extension settings. The manual picker offers all active spools, including materials and weights that differ from the slicer's requirements. Any warning is advisory.

Open **Spoolman Connect → Settings → Log** and expand **View and export log** to see the lines currently held by Prusa Connect Local and download them as a text file. This requires permission to configure the extension. The host retains up to 200 lines or 64 KiB in memory.

Set **Usage unit** to `g` (default) or `mm` for the interface and new consumption log entries. Grams use the spool's filament diameter and density. Usage without enough information for conversion remains in millimetres. You can turn off successful bookings and unassigned usage messages separately. Booking errors and decisions that need review remain visible.

The **Booking history** tab groups deductions by print and supports search by print or file name, status filters and sorting by date or consumption. Under the gear menu, **Display and spool picker → Page settings** lets you choose 10, 25, 50, 100 or all rows separately for the inventory and history. Both default to 50. Each choice is saved immediately for the signed-in user. It starts collecting confirmed, inferred and manually reviewed deductions after the update. Existing open deductions and usage awaiting a spool are also shown. Keep completed entries for `30`, `90` (default), `180` days or `unlimited` in the extension settings. Open items remain available until resolved. If you have checked that a debit is missing, you can book it from its review dialog.

If a correction is interrupted, weigh both spools and update their weights in Spoolman. Select **Weights corrected** in Booking history, Jobs or on the tool card to finish updating the booking. This leaves both weights untouched. The extension never retries a correction. Both spools stay protected from archiving until you finish.

The booking moves to the replacement spool once both steps are confirmed. It retains the original date, length and a record of each transfer. The extension adjusts material, color and weight on the original UTC days for which it recorded the section’s contributions. Earlier bookings without this detail leave daily statistics unchanged.

The **Statistics** tab shows daily averages and totals for the last 7, 30 and 365 days, plus usage by color and material. Statistics start with this update and count confirmed or manually reviewed deductions; estimated confirmation from a timestamp stays in the booking history. Choose **Add a card** on a Prusa Connect dashboard to place **Weekly filament total** in as little as two grid columns, **Filament usage** for a seven-day summary, or **Filament trend** for a daily chart and most-used material over the last 30 days.

Set the Spoolman URL under **Settings → Extensions → Spoolman Connect**. The **Settings** dialog opened with the gear in the Spoolman Connect header groups bookings, statistics, print preparation and logs. The booking history defaults to 90 days and statistics to 365 days. You can hide statistics while continuing collection, or hide them and stop collecting new data. The reset clears the visible statistics for the configured connection, without changing spool inventory, assignments or booking history.

When updating from 0.2.3, Connect Local carries over the Spoolman URL. If you customized print confirmation, material warnings or spool suggestions in the former host form, set them again in the Spoolman Connect settings after updating.

When opening the connection to Spoolman fails, the extension keeps the unsent deduction and retries with increasing delays without requiring review.

**Check Spoolman for clues about unconfirmed deductions** is off by default. When enabled, a newer last-used timestamp appears in the review dialog. It can come from another integration, so the debit stays open until you reconcile it.

## Upgrade from 0.4.1 or 0.5.x

Approve the extension's request for a database when updating in Connect Local.
The default is SQLite in the extension's data directory. An operator can select
a PostgreSQL database through Connect Local instead. Spoolman Connect imports
the active legacy settings, assignments, booking history, open deductions and
statistics on first start. The original files remain as an upgrade snapshot.
Export a fresh backup before reverting after v0.6.0 has recorded new usage.

## Move data to another Connect Local instance

Open the gear menu and go to **Data backups**. Export a JSON file from the source, set the Spoolman URL on the destination and connect the same printers. An export includes records for printers visible to the signed-in user. To restore, that user needs permission to operate every printer in the backup, and each printer must report the original tool or slot. Keep the same spool IDs in Spoolman. The restore preview lists the saved and destination record counts and pending deductions. Confirm to replace the backed-up positions and portable extension settings. Other positions keep their existing data. Older backups containing records that cannot be matched to an available printer are rejected. A restored unresolved deduction requires manual review, and extrusion counters establish a fresh baseline. Unsent section measurements in a restored backup are available for manual booking.

Backups include spool assignments, booking history, statistics and extension preferences. Keep separate backups of the Spoolman inventory and the Connect Local host configuration. Backups can contain print names and printer identifiers. The destination keeps its own Spoolman URL and automatic backup schedule. Automatic and browser backups support up to 64 MiB of JSON. Larger browser transfers are split into chunks without dropping history. The module recommends a 384 MiB process memory budget for working with large backups. Long-running storage and booking operations use indexed SQL queries. Older unassigned prints are folded into bookable unassigned usage at the configured retention period. Confirmed retired printers release settled assignments and retain their booking history and statistics until the configured retention expires. If the archive exceeds the 64 MiB limit, the backup fails without changing existing data.

When the same Spoolman inventory moves to a new address, change the URL in the host settings. Spoolman Connect compares the spool IDs and registration times it recorded at the previous address. If the inventory matches and the assignments can be verified, it keeps the existing assignments, history and statistics, including positions for printers that are offline. Outstanding deductions from the previous address remain available for review. The previous address can be offline during the change.

The extension needs to have read the original inventory at least once with this version before the URL changes. A deleted unused spool does not prevent migration if some inventory still matches and the extension can verify every active assignment and pending deduction. An inventory that cannot be identified opens with separate assignments and leaves the previous data available under its original address. Export and restore remain available for moves involving a different inventory, missing assigned spools or a server that omits spool registration times.

For a manual address migration, export the extension data before changing the address, then preview and restore it after the change. Check the mapped printers, tools and spool IDs before confirming. The restore changes only the included positions and portable settings. Older JSON restore folders are cleaned up on startup, keeping the active legacy restore and two previous ones.

Automatic backups are optional and default to every 24 hours with seven copies once enabled. Connect Local stores them in `spoolman-connect-backups` inside the extension's assigned data directory. After upgrading from a version that accepted a custom destination, new backups use the extension directory. Earlier backups can still be imported from their original location.

## Switching from a local installation to the Marketplace

Manual releases installed as `github.com/local/spoolman-connect` and the Marketplace extension have different module identities. If the Marketplace edition stops with `RESOURCE_MODULE_DATA_OWNED`, Prusa Connect has kept the old data folder and reserved it for the previous identity. Disable the extension before migrating and wait until no print is running.

1. Find the `module-data/spoolman-connect` directory beside your server's modules directory. With the default Docker configuration it is under `/config/config.d`.
2. Back up that directory by renaming it. Create a fresh directory with the original name and copy only its `assignments` subdirectory from the backup. Prusa Connect will register the new directory for the Marketplace edition on startup.
3. Enable the Marketplace extension. Confirm its Spoolman URL, using the same URL as before so it can find the copied assignments, and verify that your assignments appear before resuming printing.

## Install, update, and uninstall

<details>
<summary>Installation</summary>

Tested with Prusa Connect Local <code>0.1.0-beta.4</code>. Personal preferences use the host's per-person record store when configured; without a shared record backend they are scoped to the signed-in person in the module database. Use a Spoolman URL reachable **from the Prusa Connect server**. In Docker, use the Spoolman service name on a shared network or a reachable LAN address.

**Marketplace.** Open [Spoolman Connect in the Prusa Marketplace](https://plugin-marketplace.prusa3d.com/connect/extensions/com.github.aux.tomatemozzarella.spoolman-connect), choose **Install**, and review the requested permissions in Connect Local.

**Manual installation.** Download the matching `spoolman-connect-<version>.tar.gz` installation package from [GitHub Releases](https://github.com/TomateMozzarella/spoolman-connect/releases/latest). Use the same configuration file that your running server uses. In the shell example for your setup, replace `X.Y.Z` with the version in the archive's filename, without a leading `v`. The commands use that value for both the module version and the archive name.

For a native installation, run:

```sh
version="X.Y.Z"
archive="spoolman-connect-${version}.tar.gz"
prusa-connect module add "github.com/local/spoolman-connect@${version}" -config /path/to/config.yaml -from "/path/to/${archive}" -approve
```

On Windows, use the path to your Prusa Connect executable and Windows paths for the configuration and archive. If you run the command in PowerShell instead of a POSIX shell, substitute the actual version and archive filename directly.

For the official Docker image, the example assumes the container is named `prusa_connect` and uses `/config/config.yaml`. Adjust those values to match your deployment.

```sh
version="X.Y.Z"
archive="spoolman-connect-${version}.tar.gz"
docker cp "$archive" "prusa_connect:/tmp/${archive}"
docker exec prusa_connect /prusa_connect module add "github.com/local/spoolman-connect@${version}" -config /config/config.yaml -from "/tmp/${archive}" -approve
docker restart prusa_connect
```

Restart the Prusa Connect service or container after a manual install, when no print is running. Then open **Settings → Extensions → Spoolman Connect**, save the Spoolman URL, and open **Spoolman Connect** from the sidebar. Check that the inventory loads, then assign the spools mounted on your printer to their tool or MMU slot.

</details>

<details>
<summary>Update</summary>

- **Marketplace installation.** Open **Settings → Extensions → Spoolman Connect** and select **Update** when a newer approved version is offered. Review any new permissions.
- **Manual installation.** Download the new installation archive and repeat the example above with the new version. Keep the installed module path, server configuration, and persistent data directory the same so the update can reuse your settings and assignments. Restart Prusa Connect when idle and verify the version and your assignments in the extension.

</details>

<details>
<summary>Uninstall</summary>

Open **Settings → Extensions → Spoolman Connect** and choose **Remove**. Alternatively, on a native installation use the same configuration file as your server:

```sh
prusa-connect module remove sink:spoolman-connect -config /path/to/config.yaml
```

For Docker, run the command inside the container using `/prusa_connect` and your container's configuration path. Restart the service or container after a CLI removal. Spoolman is a separate service and retains its inventory and recorded usage.

</details>

## Release notes

See the [changelog](CHANGELOG.md) for changes in each version.

## Build from source

From the repository root, clone the Prusa Connect revision used by the release workflow, then build and test with Go and Node.js.

```sh
node scripts/setup-sdk.mjs
go test ./...
npm ci --prefix ui
node --test ui/filament.test.mjs ui/print.test.mjs
npm run build --prefix ui
```

## License

Spoolman Connect is available under the [MIT License](LICENSE). The bundled Prusa SDK and the spool SVGs from Prusa's Materials extension are covered by the [Prusa license terms](PRUSA-CONNECT-LICENSE). Developed with help from OpenAI Codex.
