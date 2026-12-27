# OpenTodo TaskNotes Bridge

[English](README.md) · [Releases](https://github.com/asraelvudogel/OpenTodo/releases) · [AGPL-3.0](LICENSE)

Eine unabhängige, inoffizielle Docker-Bridge zur bidirektionalen Synchronisation zwischen [OpenTodo](https://github.com/OpenTodoApp/OpenTodo) und Markdown-Aufgaben des [TaskNotes-Plugins](https://tasknotes.dev/) in Obsidian. Der offizielle Server und die Apps bleiben unverändert.

## Funktionen

- Lokaler Vault oder HTTPS-WebDAV
- Aufgaben, Projekte, Labels und unterstützte Beziehungen
- Archivierung, Wiederherstellung und bestätigte endgültige Löschung
- Dry-Run, persistenter Sync-State und Kompatibilitätsprüfung
- Webinterface, Richtungsstatistiken, Gotify und ntfy

## Installation

Zur [Schnellstart-Anleitung](deploy/tasknotes-bridge/README.de.md#quick-start). Zuerst eine Sicherung und einen Dry-Run durchführen.

- [Compose](deploy/tasknotes-bridge/docker-compose.yml) · [Lokaler Vault](deploy/tasknotes-bridge/docker-compose.local.yml) · [ENV-Beispiel](deploy/tasknotes-bridge/.env.example)
- [Konfiguration](deploy/tasknotes-bridge/CONFIGURATION.de.md) · [English configuration](deploy/tasknotes-bridge/CONFIGURATION.md)
- [Release-Historie](deploy/tasknotes-bridge/README.de.md#release-historie)

## Abgrenzung zu OpenTodo

Dieses Repository ist derzeit ein Fork, weil die Bridge ein angepasstes OpenTodo-CLI baut. Es ist keine offizielle OpenTodo-Distribution. Informationen zu Server, Apps und deren Releases findest du im [Originalprojekt](https://github.com/OpenTodoApp/OpenTodo).

Die [Quellcode-Übersicht](SOURCE-LAYOUT.md) erklärt die Abgrenzung. Die ursprünglichen Lizenz- und Urheberrechtshinweise bleiben gültig. Vielen Dank an die OpenTodo-Mitwirkenden.
