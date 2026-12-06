# Spoolman Connect

See which spools are assigned to your printer tools, MMU slots, and INDX positions in Prusa Connect Local. Check filament before printing, track measured usage in Spoolman, and book unassigned usage by print. You can also edit your spool inventory directly in Connect.

**[Download the latest release](https://github.com/TomateMozzarella/spoolman-connect/releases/latest)**

## Demo

See the spool picker, inventory editing, usage reconciliation, and the filament check in action.

![Spoolman Connect demo showing the printer cards, spool picker, inventory editing, usage reconciliation, and print dialog](docs/assets/demo-overview-0.2.gif)

## Features

- **Printers and tools.** Switch between printers and see all reported tools of the selected printer at once. On INDX printers, the layout follows the positions reported by Prusa Connect.
- **Spool assignments.** Search for a spool right from a tool card, fill empty tools in sequence, and clear assignments individually or for a whole printer.
- **Inventory.** Filter by material, color, manufacturer, location, and assignment status. See each spool's remaining weight and where it is assigned.
- **Filament details.** View print temperatures, diameter, density, and other spools of the same filament when available in Spoolman.
- **Automatic usage tracking.** Record consumption regardless of how a print starts when a spool is assigned and the firmware reports a supported extrusion counter. The extension log records assignments and usage.
- **Filament check.** The print dialog for files on server storage compares the estimated filament use of each G-code tool with its spool's remaining weight. It flags missing assignments and insufficient filament so you can decide whether to proceed.
- **Print with Spoolman.** The printer file action shows spool assignments per tool and asks for confirmation if any assignment is missing or a booking needs review.
- **Unassigned usage.** On a tool card, choose a spool for each print's measured consumption. Older totals, loading or purging outside a job, and samples that cross an unclear job boundary are listed separately as usage without a roll assignment.
- **Manual spool changes.** Pause the print and choose **Change spool** on the tool card. Save the new assignment before extruding from the new roll. With a continuous extrusion counter, the extension books consumption up to the switch to the old spool and subsequent consumption to the new spool.
- **Inventory edits.** Users with permission to configure extensions can update a spool's location and remaining weight or archive a spool with no assignment or unresolved debit. Open the roll from the inventory table to make changes.
- **Printer cards.** See loaded spools per tool and open the spool picker by clicking a tool.
- **Interface.** A dedicated extension page and printer tab in English and German, with Prusa spool illustrations for light and dark themes.

## Screenshots

![Inventory table and tool cards](docs/assets/inventory-0.2.jpg)

<details>
<summary>See the other screens</summary>

### Printer cards and filament check

![Color-coded printer cards](docs/assets/printer-cards-0.2.jpg)
![Filament check in the print dialog](docs/assets/filament-check-0.2.jpg)

### Inventory editing, roll changes, and usage reconciliation

![Edit remaining weight and location](docs/assets/edit-spool-0.2.jpg)
![Choose a replacement roll](docs/assets/roll-change-0.2.jpg)
![Book measured usage by print](docs/assets/unbooked-usage-0.2.jpg)

</details>

## Step-by-step demos

<details>
<summary>Change a roll during a paused print</summary>

![Find a replacement roll in the spool picker](docs/assets/roll-change-0.2.gif)

</details>

<details>
<summary>Book usage for an unassigned print</summary>

![Open unbooked usage and select a spool for a print](docs/assets/unbooked-usage-0.2.gif)

</details>

## Which print action should I use?

| Print path | Filament check before starting |
| --- | --- |
| **Storage → Print** for a file on the Prusa Connect server | Spoolman Connect shows estimated consumption and remaining weight for each reported G-code tool on the selected printer. Warnings are advisory. |
| **Print** for a file already on the printer, or a start from the printer itself | The print starts without a Spoolman confirmation. The device-file API does not provide per-tool weight estimates. |
| **Print with Spoolman** for a file already on the printer | By default, asks you to confirm the reported tool assignments. With **Confirm spool before print** disabled, it still asks when an assignment is missing or a booking needs review. |

Usage tracking works independently of the print action. Assign the correct spool to each tool and keep Spoolman reachable from Prusa Connect Local. Tracking requires the printer firmware to report a supported extrusion counter. The extension shows the counter status on each tool card.

In the print dialog for server-stored files, material warnings and spool suggestions can be turned off independently in the extension settings. The manual picker offers all active spools, including materials and weights that differ from the slicer's requirements. Any warning is advisory.

The extension's **Log** tab records assignments (previous and new spool IDs), automatic and manual bookings, inventory edits, and bookings that need review. Booking entries identify the printer, tool, spool, and length in millimetres.

## Switching from a local installation to the Marketplace

Manual releases installed as `github.com/local/spoolman-connect` and the Marketplace extension have different module identities. If the Marketplace edition stops with `RESOURCE_MODULE_DATA_OWNED`, Prusa Connect has kept the old data folder and reserved it for the previous identity. Disable the extension before migrating and wait until no print is running.

1. Find the `module-data/spoolman-connect` directory beside your server's modules directory. With the default Docker configuration it is under `/config/config.d`.
2. Back up that directory by renaming it. Create a fresh directory with the original name and copy only its `assignments` subdirectory from the backup. Prusa Connect will register the new directory for the Marketplace edition on startup.
3. Enable the Marketplace extension. Confirm its Spoolman URL, using the same URL as before so it can find the copied assignments, and verify that your assignments appear before resuming printing.

## Install, update, and uninstall

<details>
<summary>Installation</summary>

Tested with Prusa Connect Local <code>0.1.0-beta.2</code>. Use a Spoolman URL reachable **from the Prusa Connect server**. In Docker, use the Spoolman service name on a shared network or a reachable LAN address.

**Marketplace.** Once the extension is listed, open **Settings → Extensions**, find **Spoolman Connect**, choose **Install**, and review the requested permissions.

**Manual installation.** Download the matching `spoolman-connect-<version>.tar.gz` installation package from [GitHub Releases](https://github.com/TomateMozzarella/spoolman-connect/releases/latest). Use the same configuration file that your running server uses. For a native installation, run:

```sh
prusa-connect module add github.com/local/spoolman-connect@0.2.1 -config /path/to/config.yaml -from /path/to/spoolman-connect-0.2.1.tar.gz -approve
```

On Windows, use the path to your Prusa Connect executable and Windows paths for the configuration and the archive.

For the official Docker image, the example assumes the container is named `prusa_connect` and uses `/config/config.yaml`. Adjust those values to match your deployment.

```sh
docker cp spoolman-connect-0.2.1.tar.gz prusa_connect:/tmp/spoolman-connect-0.2.1.tar.gz
docker exec prusa_connect /prusa_connect module add github.com/local/spoolman-connect@0.2.1 -config /config/config.yaml -from /tmp/spoolman-connect-0.2.1.tar.gz -approve
docker restart prusa_connect
```

Restart the Prusa Connect service or container after a manual install, when no print is running. Then open **Settings → Extensions → Spoolman Connect**, save the Spoolman URL, and open **Spoolman Connect** from the sidebar. Check that the inventory loads, then assign the spools mounted on your printer to their tool or MMU slot.

</details>

<details>
<summary>Update</summary>

- **Marketplace installation.** Open **Settings → Extensions → Spoolman Connect** and select **Update** when a newer approved version is offered. Review any new permissions.
- **Manual installation.** Download the new installation archive and repeat the installation command using its version number and filename. Keep the installed module path, server configuration, and persistent data directory the same so the update can reuse your settings and assignments. Restart Prusa Connect when idle and verify the version and your assignments in the extension.

</details>

<details>
<summary>Uninstall</summary>

Open **Settings → Extensions → Spoolman Connect** and choose **Remove**. Alternatively, on a native installation use the same configuration file as your server:

```sh
prusa-connect module remove sink:spoolman-connect -config /path/to/config.yaml
```

For Docker, run the command inside the container using `/prusa_connect` and your container's configuration path. Restart the service or container after a CLI removal. Spoolman is a separate service and retains its inventory and recorded usage.

</details>

## Release notes and license

See the [changelog](CHANGELOG.md) for changes in each version.

Spoolman Connect is available under the [MIT License](LICENSE). The bundled Prusa SDK and the spool SVGs from Prusa's Materials extension are covered by the [Prusa license terms](PRUSA-CONNECT-LICENSE). Developed with help from OpenAI Codex.
