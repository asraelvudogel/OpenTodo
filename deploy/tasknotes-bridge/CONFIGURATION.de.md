# Konfigurationsreferenz · 0.3.0

[Quick Start](README.de.md) · [English](CONFIGURATION.md)

Die Tabellen enthalten sämtliche unterstützten Einstellungen des mitgelieferten Stacks. Standardwerte gelten bei nicht gesetzten oder leeren Variablen; nichtleere Werte für bearbeitbare Sync-, Benachrichtigungs- und Verlaufseinstellungen überschreiben gespeicherte Web-Einstellungen. Der mitgelieferte OpenTodo-Server besitzt weitere, nicht von der Bridge verwaltete Optionen. Pfade zu Geheimnissen sind **Containerpfade**: Dateien nur lesbar mounten und der Bridge-UID/GID Leserechte geben. Die .env privat halten.

Die alten Namen (letzte Spalte) werden weiterhin akzeptiert. Nichtleere neue Namen haben Vorrang. Beide Namen entfernen oder leer lassen, um bearbeitbare Web-Einstellungen zu verwenden.


## OpenTodo (vollständigen API-Token in den Einstellungen erstellen)

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `OPENTODO_IMAGE` | `ghcr.io/opentodoapp/opentodo:1.25.2` | Image des mitgelieferten Servers (nur Compose). | — |
| `OPENTODO_EXPECTED_VERSION` | leer | Optionale exakte Vorgabe der Serverversion; leer = automatische Kompatibilitätsprüfung. | — |
| `OPENTODO_DATA_VOLUME` | `tasknotes-bridge_opentodo-data` | Name des vorhandenen Server-Datenvolumes (nur Compose). | — |
| `OPENTODO_BASE_URL` | leer | Öffentliche Server-URL; bei Neuinstallation setzen. | — |
| `OPENTODO_SETUP_TOKEN` | leer | Zufälliger initialer Setup-Token (mind. 16 Zeichen); für die Kontoerstellung auf einem neuen Server erforderlich. | — |
| `OPENTODO_BIND` | `127.0.0.1` | Host-Bind-Adresse des mitgelieferten Servers. | — |
| `OPENTODO_PORT` | `8082` | Host-Port des mitgelieferten Servers (Container: 8080). | — |
| `OPENTODO_WEBHOOKS_ALLOW_PRIVATE` | `false` | Private Webhook-/Kalenderziele auf dem mitgelieferten Server erlauben; Risiken vorher prüfen. | — |
| `OPENTODO_TOKEN` | leer | Vollständiger API-Token des Kontos; für die Bridge erforderlich. | — |
| `OPENTODO_TZ` | `Europe/Berlin` | Zeitzone des mitgelieferten Servers. | `TZ` |
| `OPENTODO_URL` | `http://opentodo:8080` | Aus dem Bridge-Container erreichbare OpenTodo-Adresse; Standard für den mitgelieferten Server. | — |

## Container und Speicher

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `BRIDGE_IMAGE` | `ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.3.0` | Bridge-Image-Tag (nur Compose); alternativ latest oder 0.3. | — |
| `BRIDGE_REPLICAS` | `0` | 0 = gestoppt, 1 = aktiv; niemals mehr als 1 (nur Compose). | — |
| `BRIDGE_PUID` | `1000` | Numerische Benutzer-ID ohne Root-Rechte; benötigt Speicherzugriff. | `PUID` |
| `BRIDGE_PGID` | `1000` | Numerische Gruppen-ID ohne Root-Rechte; benötigt Speicherzugriff. | `PGID` |
| `BRIDGE_DATA_VOLUME` | `tasknotes-bridge_bridge-data` | Name des vorhandenen separaten Bridge-State-Volumes (nur Compose). | — |
| `BRIDGE_TZ` | `Europe/Berlin` | Zeitzone der Bridge (IANA-Name). | `TZ` |
| `BRIDGE_STORAGE` | `webdav` | webdav oder local; Wechsel erfordert separaten State. | — |
| `BRIDGE_VAULT_HOST_PATH` | leer | Vorhandener Vault auf dem Docker-Host; für lokale Compose-Ergänzung erforderlich. | — |
| `BRIDGE_VAULT_PATH` | `/vault` | Absoluter Vault-Pfad im Container (lokale Ergänzung mountet /vault). | — |
| `BRIDGE_TASKS_PATH` | `TaskNotes/Tasks` | Vorhandener Aufgabenordner relativ zum lokalen Vault. | — |
| `BRIDGE_SETTINGS_PATH` | `.obsidian/plugins/tasknotes/data.json` | Vorhandene TaskNotes-Einstellungs-JSON relativ zum lokalen Vault. | — |
| `BRIDGE_ARCHIVE_PATH` | leer | Vorhandener Archivordner relativ zum Vault; leer = aus Einstellungen ermitteln. | — |

## WebDAV (HTTPS, vorhandene Ordner; optionale Einstellungs-URL)

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `BRIDGE_WEBDAV_TASKS_URL` | leer | HTTPS-URL des vorhandenen Aufgabenordners; im WebDAV-Modus erforderlich. | `WEBDAV_TASKS_URL` |
| `BRIDGE_WEBDAV_SETTINGS_URL` | leer | HTTPS-URL der Einstellungs-JSON; leer = TaskNotes-Standardeinstellungen. | `WEBDAV_SETTINGS_URL` |
| `BRIDGE_WEBDAV_ARCHIVE_URL` | leer | HTTPS-Archivordner; leer = aus Einstellungen ermitteln. | `WEBDAV_ARCHIVE_URL` |
| `BRIDGE_WEBDAV_USERNAME` | leer | WebDAV-Benutzername; im WebDAV-Modus erforderlich. | `WEBDAV_USERNAME` |
| `BRIDGE_WEBDAV_PASSWORD` | leer | WebDAV-Passwort; erforderlich, wenn keine Passwortdatei gesetzt ist. | `WEBDAV_PASSWORD` |
| `BRIDGE_WEBDAV_PASSWORD_FILE` | leer | Pfad zur gemounteten Passwortdatei im Container; hat Vorrang vor Passwort. | `WEBDAV_PASSWORD_FILE` |

## Synchronisation und Sicherheit

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `BRIDGE_COMPATIBILITY_MODE` | `auto` | auto = Prüfung; strict = genaue CLI-/Serverversion oder Versionsvorgabe; warn = ausdrückliche Umgehung abgelehnter Probe, nicht der Versionsvorgabe. | `OT_COMPATIBILITY_MODE` |
| `BRIDGE_COMPATIBILITY_RECHECK_SECONDS` | `3600` | Erneute Prüfung unveränderter Kompatibilitätsidentität; mindestens 60 s. | `OT_COMPATIBILITY_RECHECK_SECONDS` |
| `BRIDGE_OBSIDIAN_VAULT_NAME` | leer | Exakter Vault-Name auf dem Gerät für Obsidian-Links. | `OBSIDIAN_VAULT_NAME` |
| `BRIDGE_TASKNOTES_IMPORT_ORPHANS` | `false` | Ausdrücklicher einmaliger Import verwaister IDs, nur mit neuem State und leerem Ziel. | `TASKNOTES_IMPORT_ORPHANS` |
| `BRIDGE_TASKNOTES_DRY_RUN` | `true` | true = nur Vorschau; false = echte Synchronisation. | `TASKNOTES_DRY_RUN` |
| `BRIDGE_TASKNOTES_MAX_DELETES` | `0` | Alte Obergrenze für unbestätigt verschwundene aktive Notizen; 0 blockiert diese (nicht bestätigte endgültige Löschungen). | `TASKNOTES_MAX_DELETES` |
| `BRIDGE_DELETE_PROTECTION` | `false` | Optionaler Schutz vor bestätigten endgültigen Löschungen in beiden Richtungen. | — |
| `BRIDGE_DELETE_MAX_COUNT` | `50` | Maximale Anzahl endgültiger Löschungen pro Durchlauf bei aktiviertem Schutz. | — |
| `BRIDGE_DELETE_MAX_PERCENT` | `50` | Maximaler Anteil zuvor verknüpfter Aufgaben (aktiv und archiviert) pro Durchlauf bei aktiviertem Schutz. | — |
| `BRIDGE_SYNC_INTERVAL_SECONDS` | `30` | Wartezeit nach jedem Durchlauf; 5–86400 s. | `SYNC_INTERVAL_SECONDS` |
| `BRIDGE_HEALTH_MAX_AGE_SECONDS` | `900` | Maximale Sekunden seit dem letzten erfolgreichen Durchlauf. | `HEALTH_MAX_AGE_SECONDS` |
| `BRIDGE_ARCHIVE_WARN_COUNT` | `10` | Warnung ab dieser Anzahl an Archivierungen. | `ARCHIVE_WARN_COUNT` |
| `BRIDGE_ARCHIVE_WARN_PERCENT` | `20` | Warnung ab diesem Anteil an Archivierungen (mindestens 10 aktive Aufgaben). | `ARCHIVE_WARN_PERCENT` |
| `BRIDGE_ARCHIVE_MAX_COUNT` | `100` | Maximale Anzahl reversibler Archivierungen pro Durchlauf. | `ARCHIVE_MAX_COUNT` |
| `BRIDGE_ARCHIVE_MAX_PERCENT` | `80` | Maximaler Anteil reversibler Archivierungen (mindestens 10 aktive Aufgaben). | `ARCHIVE_MAX_PERCENT` |
| `BRIDGE_LOG_LEVEL` | `INFO` | Docker-Log-Level: ERROR, WARNING, INFO, DEBUG, TRACE. | `LOG_LEVEL` |
| `BRIDGE_LOG_INCLUDE_TASK_TITLES` | `false` | Aufgabentitel in Docker-Logs aufnehmen. | `LOG_INCLUDE_TASK_TITLES` |
| `BRIDGE_LOG_INCLUDE_FIELD_CHANGES` | `false` | Unterstützte Feldänderungen in Docker-Logs aufnehmen. | `LOG_INCLUDE_FIELD_CHANGES` |

## Optional: Gotify oder ntfy

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `BRIDGE_GOTIFY_URL` | leer | Server-Basis-URL, keine Nachrichten-/Topic-URL; leer = deaktiviert. | `GOTIFY_URL` |
| `BRIDGE_GOTIFY_TOKEN` | leer | Anwendungs-/Zugriffstoken; geschützten Endpunkt verwenden. | `GOTIFY_TOKEN` |
| `BRIDGE_GOTIFY_TOKEN_FILE` | leer | Gemountete Token-Datei im Container; hat Vorrang vor Token. | `GOTIFY_TOKEN_FILE` |
| `BRIDGE_GOTIFY_ERROR_AFTER` | `3` | Meldung nach so vielen vorübergehenden Fehlversuchen; kritische Vorfälle sofort. | `GOTIFY_ERROR_AFTER` |
| `BRIDGE_GOTIFY_REMINDER_SECONDS` | `3600` | Ungelöste Vorfälle nach so vielen Sekunden erneut melden; 0 = aus. | `GOTIFY_REMINDER_SECONDS` |
| `BRIDGE_NTFY_URL` | leer | Server-Basis-URL, keine Nachrichten-/Topic-URL; leer = deaktiviert. | `NTFY_URL` |
| `BRIDGE_NTFY_TOPIC` | leer | Privater Topic-Name; bei gesetzter ntfy-URL erforderlich. | `NTFY_TOPIC` |
| `BRIDGE_NTFY_TOKEN` | leer | Anwendungs-/Zugriffstoken; geschützten Endpunkt verwenden. | `NTFY_TOKEN` |
| `BRIDGE_NTFY_TOKEN_FILE` | leer | Gemountete Token-Datei im Container; hat Vorrang vor Token. | `NTFY_TOKEN_FILE` |
| `BRIDGE_NTFY_ERROR_AFTER` | `3` | Meldung nach so vielen vorübergehenden Fehlversuchen; kritische Vorfälle sofort. | `NTFY_ERROR_AFTER` |
| `BRIDGE_NTFY_REMINDER_SECONDS` | `3600` | Ungelöste Vorfälle nach so vielen Sekunden erneut melden; 0 = aus. | `NTFY_REMINDER_SECONDS` |
| `BRIDGE_NTFY_LOG_LEVEL` | `WARNING` | Benachrichtigungsstufe: ERROR, WARNING, INFO, DEBUG, TRACE. | `NTFY_LOG_LEVEL` |
| `BRIDGE_NTFY_NOTIFY_UNCHANGED` | `false` | Durchläufe ohne Änderungen melden, sofern die Stufe dies zulässt. | `NTFY_NOTIFY_UNCHANGED` |
| `BRIDGE_NTFY_INCLUDE_TASK_TITLES` | `false` | Aufgabentitel aufnehmen (Datenschutzoption). | `NTFY_INCLUDE_TASK_TITLES` |
| `BRIDGE_NTFY_INCLUDE_FIELD_CHANGES` | `false` | Begrenzte unterstützte Feldänderungen aufnehmen (Datenschutzoption). | `NTFY_INCLUDE_FIELD_CHANGES` |
| `BRIDGE_GOTIFY_LOG_LEVEL` | `WARNING` | Benachrichtigungsstufe: ERROR, WARNING, INFO, DEBUG, TRACE. | `GOTIFY_LOG_LEVEL` |
| `BRIDGE_GOTIFY_NOTIFY_UNCHANGED` | `false` | Durchläufe ohne Änderungen melden, sofern die Stufe dies zulässt. | `GOTIFY_NOTIFY_UNCHANGED` |
| `BRIDGE_GOTIFY_INCLUDE_TASK_TITLES` | `false` | Aufgabentitel aufnehmen (Datenschutzoption). | `GOTIFY_INCLUDE_TASK_TITLES` |
| `BRIDGE_GOTIFY_INCLUDE_FIELD_CHANGES` | `false` | Begrenzte unterstützte Feldänderungen aufnehmen (Datenschutzoption). | `GOTIFY_INCLUDE_FIELD_CHANGES` |

## Optional: Webadministration

| Variable | Standard | Beschreibung | Alter Name |
|---|---|---|---|
| `BRIDGE_WEB_ENABLED` | `false` | Authentifiziertes Administrations-Webinterface aktivieren. | — |
| `BRIDGE_WEB_BIND` | `127.0.0.1` | Host-Bind-Adresse für optionale Portfreigabe (nur Compose). | — |
| `BRIDGE_WEB_PORT` | `8083` | Host-Port (nur Compose; Containerstandard 8081). | — |
| `BRIDGE_WEB_USERNAME` | `admin` | Administrator-Benutzername. | — |
| `BRIDGE_WEB_PASSWORD` | leer | Administrator-Passwort (mind. 16 Zeichen, wenn aktiviert). | — |
| `BRIDGE_WEB_PASSWORD_FILE` | leer | Gemountete Passwortdatei im Container; hat Vorrang vor Passwort. | — |
| `BRIDGE_HISTORY_RETENTION_DAYS` | `30` | Aufbewahrung des privaten Verlaufs, 1–365 Tage. | `HISTORY_RETENTION_DAYS` |
| `BRIDGE_HISTORY_INCLUDE_TASK_TITLES` | `true` | Aufgabentitel im privaten Verlauf speichern. | `HISTORY_INCLUDE_TASK_TITLES` |
| `BRIDGE_HISTORY_INCLUDE_FIELD_CHANGES` | `true` | Unterstützte Feldänderungen im Verlauf speichern. | `HISTORY_INCLUDE_FIELD_CHANGES` |
| `BRIDGE_WEB_LISTEN` | `:8081` | Interner Admin-Listener (Port-Mapping erwartet 8081). | — |

### Feste und interne Werte

Der mitgelieferte Server verwendet `OPENTODO_ALLOW_SIGNUP=false`. Das Image setzt `OPENTODO_CONFIG=/data/config.json`; unverändert lassen. Upstream-Optionen wie `OPENTODO_PROFILE` und `OPENTODO_READ_ONLY` sind für den Stack nicht erforderlich. Read-only ist mit der Bridge nicht kompatibel; stattdessen Dry-Run verwenden. `BRIDGE_ADMIN_DATA_DIR` ist ein interner Testparameter (Standard `/data/bridge`), keine unterstützte Deployment-Einstellung. `TZ` bleibt die interne Betriebssystem-Zeitzone.

Bestätigte endgültige Löschungen werden standardmäßig synchronisiert. Die optionale Löschschutzgrenze gilt nur bei aktiviertem Schutz. Archivgrenzen und die Altgrenze für unbestätigte Entfernungen sind davon unabhängig. Archiv-Prozentgrenzen gelten ab 10 aktiven Aufgaben. Eine Löschung im zuvor verknüpften Archiv erfordert ein vollständiges Inventar beider Ordner und erneute Prüfung der fehlenden Datei. OpenTodo-Purges erfordern eine explizite Sync-Löschmarkierung. Gleichzeitige Wiederherstellungen, bearbeitete Notizen, ungültige Identitäten oder fehlerhafte Inventare blockieren irreversible Änderungen. OpenTodo löscht dabei nativ zugehörige Daten und gelöschte Unteraufgaben; die Bridge verweigert den Vorgang bei bekannten gelöschten Unteraufgaben, die nicht zur Löschung vorgesehen sind.

Gotify/ntfy melden ab INFO (oder ausführlicher) die Titel endgültig gelöschter Aufgaben, auch wenn allgemeine Titelmeldungen deaktiviert sind. Private Ziele verwenden. Der authentifizierte lokale Verlauf speichert standardmäßig Aufgabentitel und unterstützte Feldänderungen; bisherige explizite ENV- und gespeicherte Einstellungen bleiben gültig.

Bei der Migration die vorhandenen Volume-Mounts beibehalten, die alte Bridge stoppen und den State sichern. Die bisherige .env nicht durch die Beispieldatei ersetzen. Konto, Ordner, Speicherart und Zugangsdaten nicht während einer ausstehenden Veröffentlichung ändern.
