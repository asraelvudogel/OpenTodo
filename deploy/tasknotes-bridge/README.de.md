# OpenTodo TaskNotes Bridge

[English](README.md) · **Public Beta 0.3.1** · AGPL-3.0

Ein separater Docker-Container synchronisiert einzelne Markdown-Aufgaben des [TaskNotes-Plugins](https://tasknotes.dev/) im Obsidian-Vault bidirektional mit [OpenTodo](https://github.com/OpenTodoApp/OpenTodo). Server und Apps bleiben unverändert.

- Lokaler Festplattenordner oder HTTPS-WebDAV
- Aufgaben, Status, Termine, Labels, Projekte und unterstützte Beziehungen
- Wiederherstellbare Archive, Löschschutz, Dry-Run, Kompatibilitätsprüfung und persistente Wiederaufnahme
- Optionales Webinterface, Sync-Verlauf, Gotify und ntfy

**Vorabversion:** Zuerst mit einer gesicherten Testumgebung arbeiten. Pro Konto/Ordner nur eine Bridge betreiben.

## Quick Start

1. [docker-compose.yml](docker-compose.yml) und [.env.example](.env.example) in einen Ordner herunterladen. Für einen lokalen Vault zusätzlich [docker-compose.local.yml](docker-compose.local.yml).

   ```sh
   cp .env.example .env
   chmod 600 .env
   ```

2. Bei vorhandenem OpenTodo `OPENTODO_URL` auf die aus dem Container erreichbare Adresse setzen und in OpenTodo einen vollständigen API-Token erstellen (`OPENTODO_TOKEN`). Alternativ den mitgelieferten Server starten: zuerst öffentliche URL `OPENTODO_BASE_URL` und zufälligen Setup-Token (mind. 16 Zeichen) setzen.

   ```sh
   docker compose up -d opentodo
   ```

   Konto und API-Token erstellen. Die interne Standardadresse lautet `http://opentodo:8080`.

3. Eine Speicherart auswählen (siehe unten). `BRIDGE_REPLICAS=0` und `BRIDGE_TASKNOTES_DRY_RUN=true` belassen. Vault, OpenTodo und Bridge-State sichern.

4. Vorschau starten. Für WebDAV:

   ```sh
   docker compose run --rm --no-deps tasknotes-bridge --dry-run
   ```

   Für lokale Dateien:

   ```sh
   docker compose -f docker-compose.yml -f docker-compose.local.yml run --rm --no-deps tasknotes-bridge --dry-run
   ```

5. Vorschau prüfen. Danach `BRIDGE_REPLICAS=1` und `BRIDGE_TASKNOTES_DRY_RUN=false` setzen. Bridge starten (für lokale Dateien dieselben `-f`-Argumente verwenden):

   ```sh
   docker compose up -d --no-deps tasknotes-bridge
   docker compose logs -f tasknotes-bridge
   ```

   Bestätigte endgültige Löschungen verknüpfter archivierter Aufgaben werden standardmäßig synchronisiert. Unbestätigte Entfernungen aktiver Notizen unterliegen weiter der separaten Altgrenze. Optionalen Löschschutz über `BRIDGE_DELETE_PROTECTION=true` aktivieren. Gleichnamige, noch nicht verknüpfte Aufgaben werden nicht automatisch zusammengeführt.

### Lokaler Vault (SSD/HDD)

```dotenv
BRIDGE_STORAGE=local
BRIDGE_VAULT_HOST_PATH=/srv/obsidian/MeinVault
BRIDGE_TASKS_PATH=TaskNotes/Tasks
BRIDGE_SETTINGS_PATH=.obsidian/plugins/tasknotes/data.json
BRIDGE_ARCHIVE_PATH=
BRIDGE_PUID=1000
BRIDGE_PGID=1000
```

Die lokale Compose-Ergänzung mountet den vorhandenen Vault nach `/vault`. Aufgaben-, Einstellungs- und Archivpfade sind relativ zum Vault. Die Ordner und Einstellungsdatei müssen bereits existieren. Das Archiv wird aus den TaskNotes-Einstellungen ermittelt oder explizit konfiguriert. Keine WebDAV-Zugangsdaten nötig. UID/GID müssen die nötigen Rechte haben; die Bridge ändert niemals rekursiv die Eigentümer des Vaults. Ein Linux-Dateisystem mit atomarem Umbenennen ohne Überschreiben verwenden. Gleichzeitige Änderungen externer Apps können in einem kurzen Zeitfenster nicht vollständig ausgeschlossen werden; keine instabilen Mounts oder Symlinks im Aufgabenordner verwenden.

### WebDAV

```dotenv
BRIDGE_STORAGE=webdav
BRIDGE_WEBDAV_TASKS_URL=https://dav.example.org/Vault/TaskNotes/Tasks/
BRIDGE_WEBDAV_SETTINGS_URL=https://dav.example.org/Vault/.obsidian/plugins/tasknotes/data.json
BRIDGE_WEBDAV_ARCHIVE_URL=
BRIDGE_WEBDAV_USERNAME=benutzer
BRIDGE_WEBDAV_PASSWORD=passwort
```

Vertrauenswürdiges HTTPS, bestehende Ordner und korrekt URL-kodierte Pfade verwenden. Die Einstellungs-URL nur weglassen, wenn bewusst die TaskNotes-Standardeinstellungen verwendet werden. Für Archivierung sind bedingte Schreibzugriffe und MOVE erforderlich.

## Konfiguration und Update

**[Alle Umgebungsvariablen mit Standardwerten und Migrationshinweisen](CONFIGURATION.de.md)**

OpenTodo-Einstellungen beginnen mit `OPENTODO_`, Bridge-Einstellungen mit `BRIDGE_`. Alte Namen werden weiterhin akzeptiert. Nichtleere neue Namen haben Vorrang. Beim Update das bisherige `/data`-Volume und dessen Inhalt, Konto und Speicherart beibehalten; nicht die bestehende `.env` überschreiben. Der Wechsel zwischen WebDAV und lokal benötigt einen getrennten Bridge-State und vorherige Prüfung per Dry-Run. Offene Journale nicht verwerfen!

Der Bridge-State ist separat vom Vault und enthält u.a. IDs, Journale und Verlauf. Bei Bedarf statt des benannten Volumes ein bestehendes Host-Verzeichnis nach `/data` mounten.

## Funktionen und Grenzen

- Titel, Beschreibung, Status, Priorität und native Labels werden bidirektional synchronisiert. Geplant entspricht dem Kalendertermin, Fällig dem Deadline-Datum.
- Ein natives Projekt und eindeutige Unteraufgaben/Abhängigkeiten; weitere Projekte als Labels. Erinnerungen, Zeiterfassung und Wiederholungen nur in unterstützten Formen. Nicht unterstützte YAML-Felder bleiben erhalten.
- Archivordner und Papierkorb werden bei konfiguriertem Archiv miteinander verknüpft; endgültige OpenTodo-Löschungen werden anhand expliziter Löschmarkierungen auf unveränderte verknüpfte Markdown-Dateien übertragen. Eine endgültig gelöschte verknüpfte Archivdatei löscht den entsprechenden Task im OpenTodo-Papierkorb. Gleichzeitige Bearbeitungen oder Wiederherstellungen blockieren irreversible Änderungen.
- Wikilinks über `BRIDGE_OBSIDIAN_VAULT_NAME` und erlaubte `obsidian:open`-Links; kein Transfer binärer Anhänge.
- Bei Konflikten oder ungültigen Dateien bleiben State und Journal erhalten. Teilweise beschädigte Aufgaben können quarantänisiert werden. Der native OpenTodo-Kalender/CalDAV bleibt unverändert.
- Webinterface optional über `BRIDGE_WEB_ENABLED=true`, langes individuelles Passwort und auskommentierten Port-Mapping-Block aktivieren (Standard lokal: Port 8083). Remote-Zugriff über HTTPS. Getrennte Richtungsstatistiken, Aufgabentitel, Feldänderungen und Filter nach Richtung, Aktion, Titel und Log-Level. Nichtleere ENV-Werte sperren entsprechende UI-Einstellungen. Alte explizite Datenschutzoptionen bleiben bestehen; bei fehlenden Titeln `BRIDGE_HISTORY_INCLUDE_TASK_TITLES=true` und `BRIDGE_HISTORY_INCLUDE_FIELD_CHANGES=true` setzen oder im Webinterface aktivieren.
- Gotify und ntfy optional, jeweils mit eigenem Log-Level und Datenschutzoptionen. Ab INFO werden die Titel endgültig gelöschter Aufgaben gemeldet. Fehler beim Nachrichtenversand beeinträchtigen den Sync nicht.

Ausführlichere Angaben zu unterstützten Eigenschaften und Wiederherstellung: [englische README](README.md).

## Release-Historie

- **0.3.1:** Eigenständige Projektdokumentation und klare Abgrenzung zum OpenTodo-Originalprojekt.

- **0.3.0:** Richtungsstatistiken, endgültige Löschung in beide Richtungen, optionaler Löschschutz, deutsche ENV-Referenz und Docker-Tags `0.3` / `latest`.
- **0.2.2:** lokaler Vault, übersichtliche ENV-Namen, generische Compose- und Dokumentationsstruktur.
- **0.2.0–0.2.1:** Webinterface, Verlauf, Gotify/ntfy und Log-Level.
- **0.1.x:** Eigenschaftsmapping, Archivierung, ETag-/Lock-Wiederaufnahme, Kompatibilitätsprüfung und Quarantäne.

[Releases und Docker-Images](https://github.com/asraelvudogel/OpenTodo/releases)
