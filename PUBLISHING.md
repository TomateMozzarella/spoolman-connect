# GitHub und Prusa Marketplace

## GitHub

1. Das öffentliche Repository `github.com/TomateMozzarella/spoolman-connect` verwenden. Die Dateien aus dem GitHub-Quellpaket in dessen Stammverzeichnis übernehmen, einschließlich `.github/`.
2. Den Modulpfad in `go.mod` entsprechend ersetzen. In einer Shell mit Git:

   ```sh
   git init -b main
   git add .
   git commit -m "Add Spoolman Connect v0.1.7"
   git remote add origin https://github.com/TomateMozzarella/spoolman-connect.git
   git push -u origin main
   ```

3. In **Settings → Pages** den Branch `main` und den Ordner `/docs` als Quelle auswählen. Die Projektseite verwendet ausschließlich relative Pfade. Bilder und GIF enthalten Beispieldaten.
4. Unter **Actions → Publish to Prusa Connect Marketplace → Run workflow** lässt sich ein Dry Run starten. Der manuelle Lauf lädt nichts zum Marketplace hoch.

## Prusa Marketplace

1. Im Marketplace-Autorenbereich einen öffentlichen RSA-Signaturschlüssel hinterlegen. Den zugehörigen privaten Schlüssel außerhalb des Repositorys erzeugen und in GitHub in der Umgebung `release` als `PRUSA_CONNECT_EXTENSION_SIGNING_KEY` speichern.
2. In der Autorenkonsole unter **Trusted publishing** die Extension-ID, das GitHub-Repository, die Workflow-Datei `.github/workflows/release.yml` und die Umgebung `release` hinterlegen. Aus `github.com/tomatemozzarella/spoolman-connect` wird `com.github.aux.tomatemozzarella.spoolman-connect`.
3. Eine GitHub-Release mit dem Tag `v0.1.7` veröffentlichen. Für den Beta-Kanal die GitHub-Release als Pre-release markieren. Der Workflow baut, signiert und übermittelt die Version zur Prüfung durch Prusa.
4. Die Screenshots aus `docs/assets/` für den Marketplace-Eintrag bereithalten. Der bestehende lokale Modulpfad `github.com/local/spoolman-connect` und der spätere Marketplace-Pfad ergeben verschiedene Extension-IDs. Das lokale Update im README verwendet weiterhin den bestehenden Pfad.

[Offizieller Prusa-Workflow und Schlüsselregistrierung](https://github.com/prusa3d/prusa-connect-marketplace-publish) · [Prusa Marketplace](https://plugin-marketplace.prusa3d.com)

Der Erweiterungscode steht unter MIT. Die Bedingungen des verlinkten Prusa-SDKs stehen in `PRUSA-CONNECT-LICENSE`.

