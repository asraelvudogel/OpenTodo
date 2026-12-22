# OpenTodo TaskNotes Bridge – deutsche Anleitung

Die Bridge synchronisiert TaskNotes-Markdown-Dateien direkt per Nextcloud-WebDAV
mit einem unveränderten OpenTodo-Server. Du verwendest weiterhin das normale
Nextcloud-Sync-Plugin in Obsidian, die offizielle Android-App und den nativen
CalDAV-Abgleich in OpenTodo. Es ist kein zusätzliches Obsidian-Plugin nötig.

## Funktionen

- Aufgaben einzeln als Markdown-Dateien, Anlegen, Ändern, Archivieren und
  Wiederherstellen in beide Richtungen; bei endgültiger Löschung bleiben
  Archivdateien standardmäßig erhalten, sofern ein Archivordner eingerichtet ist.
- Status, Prioritäten, Kontexte, Tags, native Projekte, zusätzliche Projekte
  als Labels, Unteraufgaben, auflösbare Abhängigkeiten und ihre inversen Beziehungen.
- Termine, Erinnerungen, Zeitschätzung, Zeiterfassung und unterstützte
  Wiederholungsregeln, Wikilinks und URL-Anhänge.
- Unbekannte YAML-Felder werden erhalten; nicht exakt abbildbare komplexe
  Felder werden nicht absichtlich auf ein vereinfachtes Format reduziert.
- ETag-Prüfungen, bedingte WebDAV-Schreiboperationen, Konfliktberichte,
  Löschgrenze, persistenter Zustand und Wiederanlauf, Dry-Run, Docker-Healthcheck.
- Versionierte Docker-Images und Kompatibilitätstests mit dem offiziellen Server.

Die [vollständige Feldzuordnungsmatrix](README.md#property-mapping-012)
beschreibt native, übersetzte und nur erhaltene Felder. Nicht alle
TaskNotes-/OpenTodo-Funktionen haben eine verlustfreie Entsprechung.

## Installation über Dockhand

1. Sichere OpenTodo, Vault und gegebenenfalls den bestehenden Bridge-Zustand.
   Teste zuerst mit einem separaten Test-Vault und Testkonto.
2. Erstelle einen Compose-Stack mit [dockhand-compose.yml](dockhand-compose.yml).
   Übertrage die Variablen aus [.env.example](.env.example) in Dockhand.
   Setze OPENTODO_BASE_URL auf deine öffentliche HTTPS-URL, bei Bedarf
   OPENTODO_BIND auf die LAN-Adresse des Docker-Hosts und OPENTODO_PORT=8082.
   Der OpenTodo-Container lauscht intern weiterhin auf 8080.
3. Starte zunächst mit BRIDGE_REPLICAS=0. Richte das OpenTodo-Konto ein und
   erstelle einen vollständigen API-Token. Trage ihn als OPENTODO_TOKEN ein.
4. Erzeuge ein Nextcloud-App-Passwort. Setze WEBDAV_USERNAME, WEBDAV_PASSWORD,
   WEBDAV_TASKS_URL und WEBDAV_SETTINGS_URL (Pfad zu
   .obsidian/plugins/tasknotes/data.json). Leerzeichen in URLs als %20.
   Das Archivverzeichnis wird aus den Einstellungen erkannt, falls
   moveArchivedTasks aktiviert ist; WEBDAV_ARCHIVE_URL kann es überschreiben.
   Alle Verzeichnisse müssen bereits existieren.
5. Setze OBSIDIAN_VAULT_NAME auf den exakten lokalen Vault-Namen (auf allen
   Geräten gleich). Für App-Links in OpenTodo die Obsidian-Integration
   erlauben. Die Zieldatei muss auf dem jeweiligen Gerät vorhanden sein.
6. BRIDGE_REPLICAS=1, TASKNOTES_DRY_RUN=true und TASKNOTES_MAX_DELETES=0.
   Stack neu bereitstellen. Prüfe Logs und Healthcheck. Detaillierte Planung
   über die Bridge-Konsole als passender PUID/PGID:
   `flock -n /data/sync.lock ot --json vault webdav --dry-run`.
7. Erst nach Prüfung TASKNOTES_DRY_RUN=false setzen. Löschungen gezielt
   zulassen (z. B. TASKNOTES_MAX_DELETES=1), wenn der Plan plausibel ist.
8. Kalender in OpenTodo selbst einrichten: Einstellungen → Integrationen →
   Kalender → Synchronisieren. Nextcloud-CalDAV verbinden. Die native
   Kalenderintegration bleibt unverändert. Ein geplanter Termin und eine
   Deadline sind verschiedene Eigenschaften.

## SSD-Verzeichnis anstelle eines Docker-Volumes

Die vollständige [Bind-Mount-Anleitung](README.md#prepared-ssd-bind-mount)
beschreibt die Rechte und State-Übernahme. Kurz: vorbereiteten Ordner als
/data einbinden, numerischen Docker-User passend zu PUID/PGID setzen,
cap_add entfernen und cap_drop: [ALL] beibehalten. Nicht den OpenTodo-
Datenordner einbinden. Den Wechsel vom benannten Volume nur bei
gestoppter Bridge und mit gesicherter, vollständig übernommener State-
Struktur vornehmen.

## Update und Testplan

- Prüfe die [Release-Workflows](https://github.com/asraelvudogel/OpenTodo/actions/workflows/tasknotes-bridge-release.yml)
  und die [Kompatibilitätsmatrix](README.md#upstream-compatibility-and-ghcr).
- Stoppe nur die Bridge; sichere /data. Ändere BRIDGE_IMAGE auf die geprüfte
  Version, lasse Server-Image und Datenpfade unverändert.
- Aktiviere Dry-Run. Bestehende Aufgaben sollen normalerweise keine neuen
  Creates oder Löschungen erzeugen. Danach Dry-Run deaktivieren.
- Erstelle eine Testaufgabe in Obsidian und eine in der Android-App. Prüfe
  die Übernahme, Änderungen, Status, Termine, Kontext, Projekt und Links.
- Archiviere und stelle beide Aufgaben abwechselnd auf beiden Seiten wieder
  her; prüfe Dateipfad, ID, Papierkorb und Kalendereinträge.
- Starte die Bridge neu und verifiziere, dass keine Duplikate entstehen.
- Erst nach erfolgreichen Tests mit aktuellem Backup zum Produktiv-Vault wechseln.
  Für einen anderen Account/Vault einen separaten Bridge-State einrichten.

## Gesperrte Dateien (HTTP 423) ab v0.1.6

Gesperrte Dateien werden innerhalb des bereits geplanten Sync-Journals
zurückgestellt. Andere unabhängige Pfade desselben Plans werden veröffentlicht.
Die Wartezeit beginnt bei 30 Sekunden, verdoppelt sich und beträgt maximal
600 Sekunden. Die Bridge versucht es frühestens beim nächsten regulären
Durchlauf nach Ablauf der Wartezeit erneut.

Ein neuer vollständiger Abgleich beginnt erst, wenn alle Operationen des
laufenden Journals erfolgreich abgeschlossen sind. Das schützt Abhängigkeiten,
Archivpfade, IDs und den letzten bestätigten Sync-Stand. Bei HTTP 423 während
des Einlesens darf die Bridge keinen unvollständigen Vault als Löschung werten.

Bei einem Update mit bereits vorhandenem pending.json aus v0.1.5 die gesamte
Bridge-Datenstruktur behalten. Ein vorhandener, bereits genehmigter Plan wird
im normalen Sync-Modus fortgesetzt; Dry-Run kann kein offenes Journal
abschließen. Kein Downgrade während einer offenen Veröffentlichung.
Dateien pending.json und pending-progress.json niemals einzeln löschen.
In health.json werden jetzt Anzahl gesperrter und ausstehender Operationen
und der nächste Retry als Unix-Zeit angezeigt. Der Healthcheck meldet
file-locked als unhealthy, startet den Container aber nicht selbstständig neu.
Die Bridge hebt niemals Nextcloud-Dateisperren auf und ändert keine
ETag-Schutzregeln.

## Fehlerbehebung

| Meldung | Maßnahme |
|---|---|
| Permission denied / chown | Host-Rechte aller Bridge-Dateien prüfen; vorbereiteten Bind-Mount mit numerischem user betreiben |
| flock permission denied | Lockdatei /data/sync.lock und UID der Konsole prüfen |
| HTTP 401/403 | API-Token bzw. Nextcloud-App-Passwort und Konto überprüfen |
| data.json HTTP 404 | Exakten Pfad und URL-Escaping überprüfen |
| ETag changed during inventory | Andere Clients speichern lassen; ETags und Proxy-Transformation prüfen. 0.1.5 versucht eine begrenzte Einzeldatei-Neuprüfung |
| HTTP 423 Locked / file-locked | Nextcloud-Sperre; die Bridge holt den Schreibvorgang mit Backoff nach. Journal nicht löschen |
| deletion guard | Anzahl und Ursache prüfen; nur dann die Grenze erhöhen |
| task id not in the account | Falsches Konto oder altes Frontmatter; nicht blind IDs entfernen. Für bewusstes Neuimportieren siehe unten |
| unhealthy/conflict | Logs und /data/bridge/health.json lesen; kein automatischer Reset |

Bei einer absichtlichen Migration zu einem neuen leeren Konto kann
TASKNOTES_IMPORT_ORPHANS=true mit **neuem** Bridge-State benutzt werden.
Zuerst Dry-Run, anschließend Plan prüfen, importieren und die Option
deaktivieren. Nicht für laufende Installation oder Archive verwenden.
Siehe [Migrationsanleitung](README.md#optional-one-time-orphan-id-migration).

## Quellcode, Lizenz und Updates

Die Bridge erweitert den offiziellen OpenTodo-CLI-Code (AGPL-3.0).
Der Fork bleibt die technische Build- und Upstream-Integrationsbasis.
Die Server- und Android-Versionen bleiben offiziell. GitHub Actions bauen
Bridge-Images, prüfen Kompatibilität und bereiten neue Upstream-Versionen in
Integrationsbranches vor. Keine automatische produktive Bereitstellung.

[Englische Referenz mit allen Details](README.md) · [Lizenz](../../LICENSE)
