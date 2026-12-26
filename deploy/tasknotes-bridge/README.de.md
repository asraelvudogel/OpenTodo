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

## Automatische Kompatibilitätsprüfung ab v0.1.7

Die Bridge besitzt ihre eigene modifizierte ot-CLI. Ein Update des offiziellen
OpenTodo-Containers verändert diese nicht. Deshalb prüft die Bridge vor jedem
Sync die SHA-256-Prüfsumme der **lokalen** CLI und die authentifiziert gemeldete
Serverversion. Geänderte Kombinationen werden automatisch auf das CLI-Schema,
das veröffentlichte OpenAPI-Schema für den Sync und einen funktionalen
API-Aufruf mit leerer Operationsliste geprüft. Dabei werden keine Aufgaben
angelegt, geändert oder gelöscht, keine WebDAV-Dateien berührt und kein
Sync-Cursor oder Journal verändert. Eine erfolgreiche Freigabe wird unabhängig
vom bisherigen Sync-State in /data/bridge/compatibility.json gespeichert.
Unveränderte Kombinationen werden standardmäßig stündlich nochmals geprüft.

Bei nicht kompatibler CLI/API pausiert die Bridge **vor** dem Sync, auch vor
dem Wiederaufnehmen eines ausstehenden Journals. In Dockhand erscheint
unhealthy, in health.json reason=compatibility. Sie versucht die Prüfung beim
nächsten Zyklus erneut, ohne das Journal zu löschen oder den Container
selbstständig neu zu starten. Eine kompatible spätere Version läuft wieder
automatisch weiter.

### Update in Dockhand

- Bridge stoppen, vollständigen bisherigen /data-Ordner sichern. Auch
  OpenTodo und Nextcloud regelmäßig sichern.
- BRIDGE_IMAGE auf ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.2.1
  ändern, sobald Release-CI und Veröffentlichung erfolgreich waren.
- SSD-Mount, PUID/PGID, Token und WebDAV-Konfiguration beibehalten.
- Im Bridge-Service die bisherige feste Serverversion entfernen:
  OPENTODO_EXPECTED_VERSION leer lassen; bei altem Compose auch den
  Fallback `:-1.25.2` auf `:-` ändern. Der neue Compose enthält diese Änderung.
- OT_COMPATIBILITY_MODE=auto (Standard); danach kann OpenTodo unabhängig
  aktualisiert werden. OT_COMPATIBILITY_RECHECK_SECONDS=3600 ist optional.
- Bei offenem pending.json nicht auf Dry-Run wechseln (dieser kann das
  Journal nicht fortsetzen). Ansonsten vor Aktivierung der Schreibzugriffe
  wie bisher einen Dry-Run prüfen.

| Modus | Verhalten |
|---|---|
| auto | Unbekannte Kombination testen, bei Erfolg automatisch akzeptieren; sonst blockieren. |
| strict | Nur Prüfsumme des gebauten Images und dessen getestete Serverversion bzw. expliziten Pin erlauben; zusätzlich prüfen. |
| warn | Bei einer fehlgeschlagenen Kompatibilitätsprüfung warnen und Sync versuchen (nicht empfohlen); expliziter Pin und grundlegende Schutzprüfungen bleiben aktiv. |

Der tägliche GitHub-Workflow testet zusätzlich die vorhandene Bridge gegen
das neueste offizielle Server-Release mit einem **isolierten Testkonto** und
WebDAV-Testserver. Erfolgreiche Tests benötigen keinen Merge und keine
manuelle Freigabe. Fehler erzeugen ein GitHub-Issue. Die Prüfergebnisse sind
kein vom Container abgefragtes Freigabeverzeichnis. Automatische Tests können
nicht sämtliche Änderungen der Schreibsemantik erkennen; ein Server-Update
mit unveränderter Versionsmeldung fällt erst bei der periodischen Prüfung
oder geänderten Live-Antworten auf. Datenbankmigrationen bei Serverupdates
sind unabhängig von der Bridge. Backups bleiben daher erforderlich.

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
Bridge-Images und prüfen täglich die Kompatibilität zum aktuellen offiziellen Release. Integrationsbranches werden nur bei manuell angeforderter Quellcode-Integration vorbereitet. Keine automatische produktive Bereitstellung.

[Englische Referenz mit allen Details](README.md) · [Lizenz](../../LICENSE)

## Fehlerisolierung und Gotify ab v0.1.8

Eine bereits bekannte TaskNote mit unvollständigem Frontmatter, fehlender
TaskNotes-Kennung oder fehlender ID wird zurückgestellt. Die Bridge behält
Datei, bisherige Aufgaben-ID, Hash und den letzten Abgleichsstand bei und
synchronisiert unabhängige Aufgaben weiter. Auch wenn die zurückgestellte
Datei danach fehlt, wird die Aufgabe nicht als gelöscht gewertet. Sobald
die eindeutige ursprüngliche Identität wieder erkannt wird, wird die Aufgabe
automatisch aufgenommen. Mehrdeutige IDs, unvollständige Inventare und offene
Journale blockieren weiterhin aus Sicherheitsgründen. Bei HTTP 423 bleibt
der bisherige Journalschutz bestehen. GET/PROPFIND werden bei transienten
Transportfehlern oder HTTP 502/503/504 maximal zweimal wiederholt.

In health.json stehen reason=degraded und die Anzahl quarantined.
Docker zeigt dafür unhealthy an, auch wenn übrige Aufgaben weiterlaufen.

### Gotify einrichten

1. In Gotify eine neue Anwendung „TaskNotes Bridge“ anlegen.
2. In Dockhand beim Bridge-Service diese Umgebungsvariablen setzen:

```yaml
GOTIFY_URL: https://gotify.example.org
GOTIFY_TOKEN: ${GOTIFY_TOKEN:-}
GOTIFY_ERROR_AFTER: "3"
GOTIFY_REMINDER_SECONDS: "3600"
```

Den Anwendungstoken in Dockhand als geschützte Variable hinterlegen oder
eine gemountete Token-Datei über GOTIFY_TOKEN_FILE angeben (hat Vorrang).
Die URL ist die Basisadresse ohne /message; HTTPS bevorzugen. Ohne URL
bleibt Gotify deaktiviert. Kritische Fehler bzw. Quarantäne werden sofort
gemeldet, allgemeine temporäre Fehler erst nach drei aufeinanderfolgenden
Fehlschlägen. Dauerhafte Fehler werden standardmäßig stündlich gemeldet
(0 deaktiviert Erinnerungen). Nach erfolgreicher Synchronisation folgt
eine Entwarnung. Der Benachrichtigungsstatus überlebt Neustarts. Gotify
selbst darf ausfallen, ohne die Synchronisation zu stören; der Versand
wird nach mindestens 60 Sekunden erneut versucht. Aus Datenschutzgründen
enthalten Pushs nur Fehlerkategorie und Zähler, keine Dateinamen, Inhalte,
URLs oder Zugangsdaten. Details stehen in den lokalen Logs.
Ein gestoppter Container kann keine Nachricht mehr senden.

Vor dem Update die Bridge stoppen und den vollständigen Datenordner
sichern. BRIDGE_IMAGE auf ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.2.1
ändern, sobald Release-CI das Image erfolgreich veröffentlicht hat.
Die bestehende OpenTodo-Installation und alle übrigen Einstellungen
beibehalten. Keine State- oder Journal-Dateien löschen.

## 0.1.9 — Archivierung und Sync-Diagnose

`TASKNOTES_MAX_DELETES` bleibt die strenge Obergrenze für nicht bestätigte
Verschwindevorgänge und echte Dateilöschungen (Compose-Standard 0).
Nur bestätigte, verknüpfte Archivierungen im konfigurierten Archiv erhalten
die separate Grenze: `ARCHIVE_MAX_COUNT=100`, `ARCHIVE_MAX_PERCENT=80`.
Ein Überschreiten einer Grenze blockiert; `ARCHIVE_WARN_COUNT=10` oder
`ARCHIVE_WARN_PERCENT=20` meldet, blockiert aber nicht. Prozentgrenzen gelten
ab zehn zuvor bekannten aktiven Aufgaben. ETags, Archivkonflikte, Quarantäne,
Kompatibilitätsprüfung und Journal bleiben aktiv. Eine vollständig unerklärte
Entleerung eines zuvor mit mindestens zwei Aufgaben gefüllten Bestands blockiert.

Docker: `LOG_LEVEL=INFO`; Gotify: `GOTIFY_LOG_LEVEL=WARNING`.
Beide: ERROR, WARNING, INFO, DEBUG, TRACE. Für Entwicklung z. B.:

```env
GOTIFY_LOG_LEVEL=DEBUG
GOTIFY_NOTIFY_UNCHANGED=true
GOTIFY_INCLUDE_TASK_TITLES=true
GOTIFY_INCLUDE_FIELD_CHANGES=true
LOG_LEVEL=DEBUG
```

Titel und geänderte Feldnamen sind optional; die Werte und vollständigen
Aufgabenbeschreibungen werden nicht übertragen. TRACE enthält Cursor, Dauer,
Pending-/Lock-Status und Kompatibilität, keine HTTP-Header. Gotify bleibt bei
Fehlern der Benachrichtigung vom Sync unabhängig; Incident-/Recovery-Meldungen
behalten ihre persistente Wiederholungsbremse. Regelmäßige DEBUG-Nachrichten
mit Priorität 0 können sehr zahlreich werden. Dry-Run-Nachrichten sind als
solche gekennzeichnet.

## 0.2.0 — Webinterface (optional)

In Dockhand den Bridge-Container auf Image
`ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.2.1` umstellen.
Bestehenden Host-Mount `/data`, PUID/PGID, Nextcloud/OpenTodo-Zugangsdaten
und den aktuellen Dry-Run-Modus beibehalten. Vor dem Update den Host-Ordner
sichern. **Kein zusätzlicher Container und keine Datenbank erforderlich.**

```yaml
environment:
  BRIDGE_WEB_ENABLED: "true"
  BRIDGE_WEB_USERNAME: admin
  BRIDGE_WEB_PASSWORD: "${BRIDGE_WEB_PASSWORD}"
  # Alternativ BRIDGE_WEB_PASSWORD_FILE mit gemountetem Secret.
  # Leer lassen/entfernen, wenn Änderungen im Web-UI erlaubt sein sollen:
  GOTIFY_LOG_LEVEL: ""
  GOTIFY_NOTIFY_UNCHANGED: ""
  HISTORY_INCLUDE_TASK_TITLES: ""
ports:
  - "127.0.0.1:8083:8081"
```

Der Passwortwert muss eindeutig, zufällig und mindestens 16 Zeichen lang
sein. Port-Mapping bei direktem Zugriff in der Compose-Datei ergänzen bzw.
aktivieren. Auf dem Docker-Host: http://127.0.0.1:8083. Für Zoraxy den internen
Container-Port 8081 im gemeinsamen Docker-Netz verwenden und ausschließlich
über HTTPS bereitstellen (Basic Auth; nicht direkt ins Internet freigeben).
OpenTodo auf Port 8082 bleibt unverändert. Ohne Aktivierung lauscht der
Admin-Webserver nicht; die Bridge arbeitet weiter.

- Übersicht: aktuelle Statistiken, Health- und Kompatibilitätsstatus,
  Konflikte, Quarantäne, offene Mutationen.
- Sync-Verlauf: live aktualisierte letzte 250 Berichte (Filter, Titel/Felder
  sofern aktiviert); gespeichert als private tägliche JSONL-Dateien unter
  `/data/bridge/history`, standardmäßig 30 Tage, maximal 16 MiB pro Tag.
  Das Live-API-Ergebnis ist zusätzlich auf 4 MiB begrenzt.
- Pausieren/Fortsetzen und einzelne Syncs/Dry-Runs: laufende Syncs werden
  nicht abgebrochen; manuelle Vorgänge laufen ausschließlich unter dem
  bestehenden Sync-Lock. Ein dauerhaft aktivierter Dry-Run kann nicht durch
  „Jetzt synchronisieren” versehentlich überschrieben werden.
- Verbindungstests: OpenTodo API/CLI, WebDAV (nur PROPFIND), Gotify
  (explizite Testnachricht). Kein Test schreibt Aufgaben.
- Einstellungen: Intervall, Archivierungsschutz, Log-Level, Gotify-
  Benachrichtigungsoptionen, Aufbewahrung und Datenschutz. Änderungen
  werden atomar in `/data/bridge/admin-settings.json` gespeichert und
  gelten ab dem nächsten Durchlauf. Nichtleere ENV-Werte haben Vorrang
  und sind im UI gesperrt. URLs, Konten und Zugangsdaten bleiben in ENV.

Bei pausiertem Zustand prüft Docker weiterhin die tatsächlichen Verbindungen
und Kompatibilität, aber nicht das Alter des letzten erfolgreichen Syncs;
ohne zuvor erfolgreichen Durchlauf bleibt der Healthcheck negativ.
Die Verlaufsspeicherung ist unabhängig von Gotify. Titel/Feldnamen sind
standardmäßig nicht gespeichert. Abschalten der Option ändert neue Berichte,
nicht ältere; alte Verlaufstage können bei gestopptem Container gelöscht
werden. Konfiguration, Pause und Verlauf bleiben im bestehenden Host-Mount.
Konfliktauflösung, Archiv-Wiederherstellung im UI, Quarantäneverwaltung und
Einrichtungsassistent bleiben für eine spätere Version vorgesehen. 0.2.1
ergänzt ntfy ohne Änderungen an der Aufgaben-Synchronisation.

Neu ab 0.2.0: Bei aktivierten Feldänderungen werden zusätzlich begrenzte
Vorher-/Nachher-Werte für bekannte Termin-, Prioritäts-, Status- und
Zeitschätzungsfelder gezeigt, soweit sie eindeutig ermittelt werden können.
Freitext, Beschreibungen, IDs und Zugangsdaten sind davon ausgeschlossen.

Falls ein GitHub-Push keinen Release-Lauf auslöst, kann der Workflow
„TaskNotes Bridge test and publish” auf dem Branch `tasknotes-webdav`
manuell gestartet werden; optional nimmt `release_commit` die vollständige
Commit-SHA einer älteren Version auf diesem Branch entgegen. Die Pipeline
testet und baut genau diesen Stand und veröffentlicht nur bei Erfolg.

## 0.2.1 — ntfy als Alternative zu Gotify

Im Bridge-Container unter `environment:`:

```yaml
GOTIFY_URL: ""
NTFY_URL: https://ntfy.example.org
NTFY_TOPIC: tasknotes-bridge-private
NTFY_TOKEN: ${NTFY_TOKEN:-}
NTFY_LOG_LEVEL: WARNING
NTFY_NOTIFY_UNCHANGED: "false"
NTFY_INCLUDE_TASK_TITLES: "false"
NTFY_INCLUDE_FIELD_CHANGES: "false"
NTFY_ERROR_AFTER: "3"
NTFY_REMINDER_SECONDS: "3600"
```

- `NTFY_URL` ist die Basis-URL des Servers (ohne Topic). Im ntfy-Client das
  konfigurierte Topic abonnieren. Ein leeres `NTFY_URL` deaktiviert ntfy.
  Ist auch `GOTIFY_URL` gesetzt, werden beide Dienste unabhängig bedient.
  Bestehende Gotify-Konfigurationen bleiben unverändert nutzbar.
- Für produktive Nutzung HTTPS und ein geschütztes Topic mit einem ntfy-Zugriffstoken
  mit Schreibrecht verwenden. Alternativ ist `NTFY_TOKEN_FILE` möglich
  (gemountete Datei mit Vorrang). Ohne Token sind nur entsprechend freigegebene
  Topics nutzbar; das ist für private Aufgabendaten nicht empfehlenswert.
- Die Log-Level ERROR, WARNING, INFO, DEBUG und TRACE funktionieren wie bei
  Gotify. Für jeden Sync `NTFY_LOG_LEVEL=DEBUG` und
  `NTFY_NOTIFY_UNCHANGED=true` setzen. Aufgabentitel und Feldänderungen
  werden ausschließlich nach expliziter Freigabe übermittelt. Lange Meldungen
  werden auf die ntfy-Standardgröße begrenzt; Details bleiben im lokalen Verlauf,
  soweit dessen Aufzeichnung aktiviert ist.
- Fehler, Entwarnungen, Wiederholungen und Erinnerungsintervalle werden unabhängig
  von Gotify gespeichert (`/data/bridge/ntfy.json`, ohne Token). Ein Ausfall
  des Push-Diensts beeinträchtigt den Sync und dessen Healthcheck nicht.
- Im Webinterface stehen ntfy-Einstellungen und Verbindungstest zur Verfügung.
  Der Test sendet eine Nachricht an jeden konfigurierten Dienst. URL, Topic und
  Token verbleiben ausschließlich in der Docker-Konfiguration.
- Bei bestehendem Compose-Stack die gewünschten NTFY-Variablen unter
  `environment:` des Bridge-Containers ergänzen. Das Datenverzeichnis und alle
  übrigen Einstellungen beibehalten; kein Neuimport erforderlich.
