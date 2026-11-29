# Spoolman Connect

Manage Spoolman reels and track filament usage directly in Prusa Connect Local. Works with single-tool printers, toolchangers, and MMU slots.

<p align="center">
  <strong><a href="https://github.com/TomateMozzarella/spoolman-connect/releases/latest">Download the installation package</a></strong>
  · <a href="CHANGELOG.md">Changelog</a>
  · <a href="LICENSE">MIT License</a>
</p>

<p align="center">
  <img src="docs/assets/overview-v0.1.10.gif" alt="Demo showing printer selection, tool cards, and the searchable spool picker" width="850">
</p>

## Features

- **Printers and tools.** Switch between printers and see all reported tools of the selected printer at once. On INDX printers, the layout follows the positions reported by Prusa Connect.
- **Spool assignments.** Search for a spool right from a tool card, fill empty tools in sequence, and clear assignments individually or for a whole printer.
- **Inventory.** Filter by material, color, manufacturer, location, and assignment status. See each spool's remaining weight and where it is assigned.
- **Filament details.** View print temperatures, diameter, density, and other spools of the same filament when available in Spoolman.
- **Automatic usage tracking.** Record consumption regardless of how a print starts when a spool is assigned and the firmware reports a supported extrusion counter. The extension log records assignments and usage.
- **Filament check.** The print dialog for files on server storage compares the estimated filament use of each G-code tool with its spool's remaining weight. It flags missing assignments and insufficient filament so you can decide whether to proceed.
- **Print with Spoolman.** The file action asks when a spool is missing and can optionally ask you to confirm assigned spools before starting.
- **Interface.** A dedicated extension page and printer tab in English and German, with Prusa spool illustrations for light and dark themes.

<details>
<summary>Install, update, and uninstall</summary>

Tested with Prusa Connect Local <code>0.1.0-beta.2</code>. The Prusa Connect server needs access to your Spoolman instance.

```sh
prusa-connect module add github.com/local/spoolman-connect@0.1.12 \
  -config /path/to/config.yaml -from /path/to/spoolman-connect-0.1.12.tar.gz -approve
```

Enter your Spoolman address under **Settings → Extensions → Spoolman Connect**. For Docker, copy the archive into the container, run the installation command there, and restart the container when no print is running.

To update, use the same module path with the new version and archive. To uninstall, select **Remove** in the extension settings.

</details>

Built on Prusa Connect by Prusa Research. The bundled Prusa SDK and the spool SVGs from Prusa's Materials extension are covered by the [Prusa license terms](PRUSA-CONNECT-LICENSE). Developed with help from OpenAI Codex.
