# Spoolman für Prusa Connect Local

Wähle aus deinem Spoolman-Bestand eine Rolle pro Druckkopf oder MMU-Slot. Die Rollenauswahl ist in der Erweiterungsübersicht und im Tab **Spoolman** jedes Druckers verfügbar. Der Restbestand in Gramm kommt direkt von Spoolman.

![Spoolman-Übersicht mit Beispieldaten](docs/assets/overview.png)

[Rollenauswahl als GIF](docs/assets/assignment.gif) · [Filamentdetails](docs/assets/details.png) · [GitHub-Pages-Quellseite](docs/index.html) · [Veröffentlichung vorbereiten](PUBLISHING.md)

[Beispiel mit mehreren Werkzeugen](docs/assets/multi-tool.png) · [Beispiel mit mehreren Druckern](docs/assets/multi-printer.png)

Über **Rolle auswählen** öffnet sich eine durchsuchbare Auswahl direkt an der Werkzeugkarte. Ein Klick auf den Filamentnamen im Bestand öffnet die Details und zeigt verfügbare Spoolman-Daten sowie die Rollen desselben Filaments. Die Erweiterung übernimmt die Sprache der Prusa-Connect-Oberfläche für Deutsch und Englisch. Das Erweiterungslog protokolliert Verbindungsstatus, geänderte Zuordnungen und Abbuchungen.

Bei Druckern mit mehreren Werkzeugen oder MMU-Slots öffnet **Freie Werkzeuge belegen** die Rollenauswahl für die erste freie Position. Nach jeder Zuordnung springt die Auswahl zur nächsten freien Position am selben Drucker. Bereits zugeordnete Rollen sind in diesem Modus ausgeblendet. Im Bestand zeigt die Spalte **Am Drucker**, wo eine Rolle zugeordnet ist.

Im Drucker unter **Dateien** bietet das Menü einer Druckdatei **Print with Spoolman** an. Wenn keine Rolle zugeordnet ist, fragt diese Aktion vor dem Start nach. Mit `confirm_spool_before_print` in den Erweiterungseinstellungen fragt sie auch bei vorhandenen Zuordnungen nach. Die offen gehaltene Weboberfläche kann bei einem erkannten laufenden Druck ohne Rolle warnen. Druckstarts über die Standardaktion, den Drucker oder andere Programme laufen außerhalb der Vorabprüfung. Die Verbrauchsbuchung funktioniert bei allen Startwegen, sobald eine Rolle zugeordnet ist und die Firmware einen auswertbaren Filamentzähler meldet.

Built on Prusa Connect by Prusa Research. Der Erweiterungscode steht unter MIT. Für das mit den ausführbaren Dateien verlinkte Prusa-SDK gelten die Bedingungen in `PRUSA-CONNECT-LICENSE`.

Mit Unterstützung von OpenAI Codex entwickelt. KI wirkte beim Entwurf, beim Code, bei Tests und Dokumentation mit.

## Voraussetzungen

- Prusa Connect Local mit Weboberfläche. Dieses Paket wurde für **0.1.0-beta.2** gebaut. Spätere Versionen können Änderungen am SDK enthalten.
- Eine vom Prusa-Connect-Server erreichbare Spoolman-URL, z. B. `http://spoolman:7912` in einem gemeinsamen Docker-Netz oder `http://192.168.1.20:7912` im LAN.
- Für die automatische Abbuchung muss der Drucker pro Position einen Extrusionszähler in Millimetern samt Zähler-ID melden. Das Modul prüft die Telemetrie unabhängig vom Druckermodell. Im Spoolman-Tab steht, ob die Daten für die Position vorliegen.

## Lokal installieren oder aktualisieren

Verwende die Prusa-Connect-Binärdatei, die zu deiner Installation gehört. Setze den absoluten Pfad zur tatsächlich verwendeten `config.yaml` und zum heruntergeladenen Release ein. Denselben Konfigurationspfad auch beim Start von Prusa Connect verwenden.

```sh
prusa-connect module add github.com/local/spoolman-connect@0.1.7 \
  -config /pfad/zur/config.yaml \
  -from /pfad/zu/spoolman-connect-0.1.7.tar.gz \
  -approve
```

Unter Windows heißt der Befehl je nach Download z. B. `prusa_connect_windows_amd64.exe`. Führe den Befehl dort auf einer Zeile aus. Bei Docker muss die Datei für den Container erreichbar sein, und der Aufruf muss dieselbe Konfiguration und dieselben persistenten Volumes wie der laufende Dienst verwenden.

In **Einstellungen → Erweiterungen → Spoolman** den Wert `spoolman_url` hinterlegen. Eine weggelassene Protokollangabe wird als HTTP behandelt. Ein abschließender Schrägstrich ist optional. Alternativ der Installation `-settings /absoluter/pfad/spoolman.json` mitgeben:

```json
{"spoolman_url":"http://spoolman:7912"}
```

Öffne danach die Seite **Spoolman** oder den Drucker-Tab und wähle die geladene Rolle vor Druckbeginn. Ändere die Zuordnung beim Rollenwechsel. Wenn die Firmware einen Wechsel der Tag-ID meldet, wird die bisherige Zuordnung gelöst. Spoolman verwendet seine eigenen Filamentdaten, um die gemessene Länge in Gewicht umzurechnen.

Das Modul liest die Zähler etwa alle zehn Sekunden und berücksichtigt damit auch Extrusion außerhalb eines Druckjobs. Bei einem Zählerwechsel beginnt es am neuen gemeldeten Stand. Eine Buchung mit unklarem Ergebnis wird mit Rolle und Länge angezeigt. Prüfe sie in Spoolman, trage den Verbrauch bei Bedarf dort nach und bestätige die Prüfung in Prusa Connect, damit die Erfassung weiterläuft.

## Aktualisieren und deinstallieren

Für ein Update denselben Installationsbefehl mit dem neuen Archiv und der neuen Versionsnummer ausführen. Der Modulpfad bleibt derselbe. Bei Docker die Weboberfläche nach einem Container-Neustart neu laden.

Unter **Einstellungen → Erweiterungen → Spoolman → Entfernen** lässt sich die Erweiterung deinstallieren. Alternativ:

```sh
prusa-connect module remove sink:spoolman-connect -config /pfad/zur/config.yaml
```

Das Modul-Datenverzeichnis bleibt für eine spätere Installation erhalten. Die Spoolman-Datenbank wird dabei nicht verändert.

## Bauen und testen

Go 1.26.11 und Node.js sind für den Quellcode-Build erforderlich.

```sh
git clone --depth 1 --branch v0.1.0-beta.2 https://github.com/prusa3d/prusa-connect.git .core
go test ./...
npm ci --prefix ui
npm run build --prefix ui
```

Das Web-Bundle liegt unter `ui/dist/ui/`. Ein lokales Release enthält `module.yaml`, `openapi.json`, den Ordner `ui/` aus `ui/dist/` und pro Plattform die per `go build -trimpath` erzeugte Datei `spoolman-connect_<GOOS>_<GOARCH>` mit `.exe` unter Windows.

## Einreichung im Prusa Marketplace

1. Den entpackten Quellcode in ein öffentliches GitHub-Repository übernehmen. Den Modulpfad in `go.mod` an `github.com/<owner>/<repo>` angleichen. Die Marketplace-ID ergibt sich aus diesem Pfad.
2. Im [Prusa Marketplace](https://plugin-marketplace.prusa3d.com) im Autorenbereich den öffentlichen Signaturschlüssel und das Repository samt Workflow `.github/workflows/release.yml` als Trusted Publisher registrieren. Den privaten Schlüssel als GitHub-Secret `PRUSA_CONNECT_EXTENSION_SIGNING_KEY` in der Umgebung `release` hinterlegen.
3. Eine GitHub-Release mit dem Tag `v0.1.7` veröffentlichen. Der enthaltene Workflow baut die Plattformen, attestiert den Build, signiert das Archiv und reicht es zur Prüfung bei Prusa ein.

Die [offizielle Prusa-Publish-Action](https://github.com/prusa3d/prusa-connect-marketplace-publish) dokumentiert Registrierung, Testlauf und Freigabe. Die manuelle Installation oben funktioniert unabhängig von der Einreichung.

