# Changelog

## 0.7.0

### Features

- Show recorded spool usage in the Jobs table and per-tool booking details on a job's page.
- Display the OpenPrintTag full filament weight reported by a printer, using the nominal value when the actual value is absent.
- Refine dropdowns, tab indicators and switches. Show loading placeholders on the first dashboard load and transfer progress during backups.
- Use a clearer scale icon in spool details.
- Show the spool name and open spool details directly from booking history. Browse the spool's retained bookings in a dedicated tab, with grouped usage outside a print and access to each individual booking.
- Open individual bookings directly from the grouped usage title. Show a color-matched spool icon with a tooltip in the Jobs table, job details, and individual booking dialog.
- Match early open and pending bookings to their job, and show pending usage in grams when the spool profile is known.
- Keep the spool dialog the same size across its details and history tabs. Refine Storage picker controls and loading and backup progress states.
- Display spool IDs without a hash prefix across the extension.
- Highlight a newly available version with a brief badge animation. Draw a checkmark when a backup download starts or a restore succeeds. Respect the reduced-motion preference.

### Fixes

- Label measured spool usage outside a print correctly. Collapse adjacent entries for the same printer, tool, spool and booking status into a total with expandable details.
- Keep assignment buttons on one line and open the pause explanation in a popover without resizing the inventory row.
- Show the slicer color before the material in the filament check. Align grouped booking titles and dates in spool history.

## 0.6.0

### Features

- Support Prusa Connect Local 0.1.0-beta.4 and later. Save favorites, picker ordering, page sizes, and the print warning preference per signed-in user.
- Add a weekly filament total card that fits in two dashboard grid columns.
- Refine dropdown hover and selection states, replace the inventory favorites button with a compact star, and animate dashboard and settings tab changes.
- Use matching borderless close icons throughout dialogs and align printer actions with the bottom of tool cards.
- Put the favorites toggle next to the spool search in the dashboard and both print flows. Add a spool icon and version header to Help.

### Database and architecture

- Use host-granted SQLite by default, with PostgreSQL available as an alternative.
- Automatically import legacy JSON settings, assignments, booking history, open deductions and statistics. Keep the original files as an upgrade snapshot.
- Store position state, individual bookings and daily usage in separate tables. Index spool assignments, pending deductions, booking lookups and statistics.
- Settle each debit and its statistics atomically without rereading or rewriting the entire history. Serialize SQLite writers and allow concurrent snapshot reads.
- Aggregate all authorized printer statistics in one consistent database snapshot, including material and color breakdowns.

### Bug fixes and reliability

- Avoid writing empty records for disconnected printers and unobserved feeder slots. Save the first valid counter reading with its printer and tool identity in one operation.
- Handle missing or null material and color categories during database migration.
- Keep stale open-print usage available for review and prune records of removed printers according to retention rules.
- Detect changes to earlier pages of large responses and reload them to prevent missing or duplicated records. Page large inventories as well as positions and statistics.
- Stream backup imports, restore authorized positions and preferences atomically, and serialize large backup operations to reduce peak memory. Reduce the module memory budget from 512 MiB to 384 MiB.

### Security

- Keep personal settings scoped to the signed-in user and reject unknown picker-layout fields.
- Preserve the existing printer visibility and operate-permission checks for backup export, preview and restore. Keep backups and temporary transfers inside the granted data directory.
- Classify database failures without exposing connection credentials in logs.

### API and development

- Provide dedicated upload and download routes for large backups, retaining the deprecated transfer endpoint for compatibility.
- Document retryable backup failures and paginated responses in OpenAPI.
- Split storage, position tracking, usage aggregation and HTTP handling into internal packages. Test migrations, booking durability, permissions and concurrent operations on SQLite and PostgreSQL.

## 0.5.1

### Bug fixes

- Page printer assignments, booking history and usage statistics below the Connect host's response limit. The dashboard loads all pages automatically.
- Match the update notice height to the dashboard's action buttons.
- Keep the settings dialog the same size across tabs, with scrollable content when needed.

## 0.5.0

### Features

- Search inventory on mobile and open all filters from one button. Toggle favorites with the star in the filter dialog and see how many filters are active.
- Use the scale icon in spool details to adjust remaining weight. Narrow printer views show grams when there is too little space for a progress bar.
- Open Help for the installed version, project links and expandable instructions. Switch settings topics in tabs styled like the dashboard.
- See when a printer is printing or paused. A centered, optional confirmation appears when you change a spool assignment during a print.
- Filter consumption totals, daily trends and breakdowns by material and color to one printer or show totals for all visible printers.
- Use consistent dropdown menus and rounded controls throughout Spoolman Connect.

### Tracking and backups

- Track extrusion and print changes from Prusa Connect events, with periodic reconciliation if events are missed or the connection drops. Process independent printers concurrently and coordinate deductions that affect the same spool.
- Keep measured use with the correct print when Prusa Print Queue starts the next job. Unassigned use stays available for later booking. Automatic queue starts were verified in simulation.
- Keep assignments, booking history and statistics when the same Spoolman inventory moves to a verified new address. A deleted unused spool no longer blocks migration. Uncertain deductions remain available for manual review.
- Export and restore up to 64 MiB of backup JSON. Transfer larger browser backups in chunks and stream browser exports and automatic backups to avoid holding a second serialized copy in memory.
- Clean up old restore folders at startup while keeping the active restore and two previous completed restores. Keep temporary transfer files inside the extension data directory.

### Bug fixes and reliability

- Store booking history and consumption statistics separately from assignment and counter state. Migrate existing records and preserve historical booking labels.
- Finish persisted deductions when a browser request is canceled, keep unrelated printer positions active during archival and recover the filament profile when Spoolman returns no usable details after a successful deduction.
- Sync directory updates after replacing data files on Linux and calculate restore preview tokens incrementally.

### Security

- Apply the v0.4.1 backup safeguards to large transfers. Export records for visible printers only, require permission to operate every affected printer before preview or restore, and preserve data outside the restore.
- Check printer permissions before holding the exclusive write lock. Require a fresh restore preview if the active data store changes during the check.

### API and development

- Document dedicated endpoints for spool assignments, bookings, acknowledgements and retries while retaining the original compatibility route. Use consistent English API errors with stable codes.
- Separate the Spoolman HTTP client, atomic JSON writes, booking history and backup transfers into internal packages. Set up and verify the pinned Prusa SDK with one command.

## 0.4.1

### Security

- Store automatic backups inside the extension data directory. Ignore custom paths saved by earlier versions and reject new custom paths.
- Include only printers visible to the signed-in user in manual backup exports.
- Require permission to operate every affected printer before previewing or restoring a backup.

### Bug fixes

- Keep assignments, booking history and consumption statistics for printers and tools outside the restore intact.

## 0.4.0

### Features

- Show material, color, spool ID and remaining weight in both print flows. Choose a replacement without leaving the dialog. The Storage section shows the slicer requirements and predicted remaining weight when the file metadata supports it.
- Pin favorite spools in this browser and filter by favorites. Choose which priority groups appear first in the spool pickers. Use the same search and filters across print flows, with the slicer color still guiding suitable suggestions.
- Show a color-coded fill level when the initial weight is known. Display inventory as cards on small screens.
- Redesign spool details and provide a separate weight adjustment dialog. Edit the location and note, or open Spoolman from the detail view when available.
- Add a refresh icon, last successful sync, and status information. Refresh on relevant printer events and shared browser changes, with periodic refresh as a fallback.
- Show the installed version and an update indicator when Connect Local reports an update.
- Switch between amounts and percentages in the statistics charts with one control.

### Bug fixes

- Fix statistics aggregation when older records lack material or color categories. Preserve the active statistics generation when restoring a backup without a source statistics key.
- Preserve booking review hints after connection recovery and manual retries. Retain filament profiles across settings changes and load archived spool profiles when acknowledging an existing booking.
- Accept Unicode notes and locations up to their documented character limits.
- Keep automatic backups running after clock corrections and reuse verification results for unchanged backup files.

### Security and reliability

- Require an authenticated viewer for inventory and print policy reads. Keep inventory changes and printer operations subject to their existing permissions.
- Restrict automatic backup writes to the opened backup directory. Ignore incomplete backups and reject invalid dates, quantities and spool IDs during import.
- Allow tracking and backup workers to finish shutdown handling and limit the time spent waiting for printer discovery.

## 0.3.0

- Keep the Spoolman URL in the host settings and group other options in a full-size dialog opened from the extension header.
- Add searchable booking history and separate remembered page sizes for history and inventory. Refresh inventory, history and statistics from the header.
- Export and restore extension data with a preview, and keep scheduled backups with a configurable interval, destination and retention count.

- Group extension settings and pair log viewing with the log download.
- Add statistics visibility, collection, retention and reset controls, and a percentage view for material and color charts.
- Use in-app confirmation dialogs for spool changes, archiving and bulk unassignment.

- Resume deductions automatically after a connection could not be established, without replaying a deduction with an unknown outcome by default.
- Add a Statistics tab and a dashboard card for recorded filament usage.

- Show measured consumption in grams where the spool's filament properties are known, with a millimetre option for the interface and new log entries.
- Let operators suppress routine booking and unassigned-use log messages separately and export the extension log as text.

- Add a sortable Last used column and show the material in the spool picker.
- Group bookings by print in a sortable, paginated history tab with configurable retention.
- Let operators retry a missing debit from its review dialog after checking Spoolman.
- Optionally check for a newer last-used timestamp and show it as a hint in the deduction review.

## 0.2.3

- Show paused filament deductions in a compact status row with a review dialog that identifies the spool and amount.
- Record the reason when a new deduction cannot be confirmed so it can be reviewed in Spoolman before tracking resumes.

## 0.2.2

- Show spool confirmation for printer-stored files in a styled dialog with one row per tool.

## 0.2.1

- Show tools that need review first and fold away passing checks in larger tool lists.
- Rank spool suggestions by the sliced color when available, and put the spool search above the suggestions in the picker.
- Let the inventory table use the full available width and label the action for an assigned tool “Change spool”, including when the printer is offline.
- Optionally warn if the assigned spool material differs from the sliced file.
- Optionally suggest suitable spools in the print dialog based on material and remaining weight. The manual picker still offers all active spools.
- Keep the filament check compact and show suggestions in the expandable spool picker.
- Enable spool confirmation by default for the printer file action.
- Record assignment changes, usage bookings, inventory edits, and uncertain debits with consistent event names in the extension log.
- Match explicit spool IDs exactly and omit the Spoolman URL path from transport errors in logs.

## 0.2.0

- Show missing spool assignments per tool when starting a printer file with Spoolman.
- Keep measured usage from unassigned tools for later booking to a spool.
- List unassigned usage by print and tool when the firmware provides a job ID.
- Split measured usage between the previous and new spool when changing the assignment during a paused print.
- Edit spool location or remaining weight and archive unused spools from the inventory.
- Show loaded spools on printer cards and link each tool to its spool picker.
- Reject stale assignment changes and rebalance the inventory table columns.
- Show numbered, color-coded spool icons on printer cards and open a compact dialog for reviewing unbooked prints.
- Preserve ambiguous counter movement after a spool-tag change and ignore samples from outdated Spoolman settings.
- Pin the Marketplace publishing workflow to the reviewed release and refresh the screenshots and demos.

## 0.1.15

- Updated the Marketplace description to highlight spool assignments, per-tool filament checks, and automatic usage tracking.
- Submit new versioned GitHub releases to Prusa automatically with their matching changelog entry.

## 0.1.14

- Keep inventory column widths and row heights stable when assigning spools and label the printer column **Printer**.
- Document how to move assignments from a local installation to the Marketplace edition.

## 0.1.13

- Package the Prusa license notice inside the spool artwork bundle so the Marketplace accepts the release layout.

## 0.1.12

- Added a per-G-code-tool filament check to the print dialog for files on server storage.

## 0.1.11

- The spool picker closes when you click outside the tool actions.

## 0.1.10

- Moved spool selection onto the tool cards and removed the separate tool toolbar.
- The searchable picker opens over the page without moving the tool cards or inventory.
- Added more room for remaining weight on compact tool cards.

## 0.1.9

- Added the original Prusa spool illustrations for light and dark themes.
- Added an animated overview and expanded the feature list in the README.

## 0.1.8

- Added a printer selector and compact cards for all tools on the selected printer.
- Slimmed down the spool illustration while keeping the cards the same height.
- Simplified the public documentation and made the download and license easier to find.
- GitHub Releases now include the installation archive and version-specific release notes.

## 0.1.7

- Unified the navigation and page title under the name Spoolman Connect.
- Updated the spool illustration, kept occupied and empty cards the same height, and made the selection outline clearer.
- Added an assignment filter and synchronized the tool selector with the inventory table.

## 0.1.6

- Vertically centered printer images and added horizontal scrolling for multiple printers.
- Synchronized tool selection between cards and the inventory table. Added controls to clear individual or all eligible assignments on a printer.
- Refined the spool illustration and added feedback on the tool card and inventory row.
- Updated the project page and installation, update, and removal instructions.

## 0.1.5

- Moved the printer image to the left of the tool cards and updated the spool illustration.
- Added a details icon to the filament name cell and made the details dialog dismissible by clicking the backdrop.
- Added **Print with Spoolman** with optional spool confirmation before starting.
- Added a warning in the web interface when a print is detected on a printer without an assigned spool.
