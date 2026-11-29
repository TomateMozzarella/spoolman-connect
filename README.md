# Spoolman Connect

Spoolman-Rollen und Filamentverbrauch direkt in Prusa Connect Local. Für einen einzelnen Drucker, mehrere Werkzeuge und MMU-Slots.

<p align="center">
  <strong><a href="https://github.com/TomateMozzarella/spoolman-connect/releases/latest">Installationspaket herunterladen</a></strong>
  · <a href="CHANGELOG.md">Changelog</a>
  · <a href="LICENSE">MIT-Lizenz</a>
</p>

<p align="center">
  <img src="docs/assets/overview-v0.1.10.gif" alt="Demo mit Druckerwechsel, Werkzeugübersicht und durchsuchbarer Rollenauswahl" width="850">
</p>

## Funktionen

- **Drucker und Werkzeuge:** Drucker wechseln und alle Extruder oder MMU-Slots des gewählten Druckers auf einen Blick sehen. Bei INDX richtet sich die Werkzeugansicht nach den Positionen, die Prusa Connect meldet.
- **Rollenzuordnung:** Direkt am Werkzeug nach einer Rolle suchen, freie Werkzeuge nacheinander belegen und Zuordnungen einzeln oder pro Drucker lösen.
- **Bestand:** Nach Material, Farbe, Hersteller, Lagerort und Zuordnung filtern. Restgewicht und zugehörigen Drucker samt Werkzeug ablesen.
- **Filamentdetails:** Drucktemperaturen, Durchmesser, Dichte und weitere Rollen desselben Filaments anzeigen, sofern die Daten in Spoolman hinterlegt sind.
- **Automatische Abbuchung:** Verbrauch bei jedem Druckstartweg erfassen, wenn eine Rolle zugeordnet ist und die Firmware einen auswertbaren Extrusionszähler liefert. Das Erweiterungslog zeigt unter anderem Zuordnungen und Buchungen.
- **Filamentprüfung:** Im Druckdialog für Dateien im Server-Speicher Bedarf und Restgewicht pro belegtem G-Code-Werkzeug prüfen. Fehlende Zuordnungen und zu wenig Filament werden angezeigt. Die Prüfung ist ein Hinweis im Dialog.
- **Druckstart:** Über **Print with Spoolman** bei fehlenden Rollen nachfragen und optional jede Zuordnung vor dem Start bestätigen.
- **Oberfläche:** Eigene Erweiterungsseite und Drucker-Tab auf Deutsch und Englisch, mit Prusa-Spulenmotiven für helle und dunkle Darstellung.

<details>
<summary>Installation, Update und Deinstallation</summary>

Getestet mit Prusa Connect Local <code>0.1.0-beta.2</code>. Spoolman muss vom Prusa-Connect-Server erreichbar sein.

```sh
prusa-connect module add github.com/local/spoolman-connect@0.1.12 \
  -config /pfad/zur/config.yaml -from /pfad/zu/spoolman-connect-0.1.12.tar.gz -approve
```

Unter **Einstellungen → Erweiterungen → Spoolman Connect** anschließend die Spoolman-Adresse speichern. Bei Docker das Archiv in den Container kopieren, den Befehl dort ausführen und den Container neu starten, sobald kein Druck läuft.

Für ein Update den gleichen Modulpfad mit der neuen Versionsnummer und dem neuen Archiv verwenden. Zum Deinstallieren in den Erweiterungseinstellungen **Entfernen** wählen.

</details>

Built on Prusa Connect by Prusa Research. Für das eingebundene Prusa-SDK und die Spulen-SVGs aus der Prusa-Materials-Erweiterung gelten die [Prusa-Lizenzbedingungen](PRUSA-CONNECT-LICENSE). Mit Unterstützung von OpenAI Codex entwickelt.
