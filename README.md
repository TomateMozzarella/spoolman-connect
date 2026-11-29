# Spoolman Connect

Spoolman-Rollen und Filamentverbrauch direkt in Prusa Connect Local. Für einen einzelnen Drucker, mehrere Werkzeuge und MMU-Slots.

**[Installationspaket herunterladen](https://github.com/TomateMozzarella/spoolman-connect/releases/latest)** · [Changelog](CHANGELOG.md) · [MIT-Lizenz](LICENSE)

<img src="docs/assets/overview.png" alt="Spoolman Connect mit Drucker- und Werkzeugauswahl" width="850">

- Rollen pro Werkzeug zuordnen, den Bestand filtern und Filamentdetails anzeigen.
- Verbrauch automatisch abbuchen, wenn die Firmware einen auswertbaren Extrusionszähler liefert. Das gilt für alle Druckstartwege.
- Optional Rollen vor dem Start über **Print with Spoolman** bestätigen.

<details>
<summary>Installation, Update und Deinstallation</summary>

Getestet mit Prusa Connect Local <code>0.1.0-beta.2</code>. Spoolman muss vom Prusa-Connect-Server erreichbar sein.

```sh
prusa-connect module add github.com/local/spoolman-connect@0.1.8 \
  -config /pfad/zur/config.yaml -from /pfad/zu/spoolman-connect-0.1.8.tar.gz -approve
```

Unter **Einstellungen → Erweiterungen → Spoolman Connect** anschließend die Spoolman-Adresse speichern. Bei Docker das Archiv in den Container kopieren, den Befehl dort ausführen und den Container neu starten, sobald kein Druck läuft.

Für ein Update den gleichen Modulpfad mit der neuen Versionsnummer und dem neuen Archiv verwenden. Zum Deinstallieren in den Erweiterungseinstellungen **Entfernen** wählen.

</details>

Built on Prusa Connect by Prusa Research. Für das eingebundene Prusa-SDK gelten die [SDK-Lizenzbedingungen](PRUSA-CONNECT-LICENSE). Mit Unterstützung von OpenAI Codex entwickelt.

