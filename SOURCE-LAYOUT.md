# Source layout and upstream boundary

Upstream: https://github.com/OpenTodoApp/OpenTodo (AGPL-3.0). This fork retains upstream source and history for the adapted CLI build; upstream applications are not shipped by the bridge image.

| Path | Role |
| --- | --- |
| deploy/tasknotes-bridge/ | Bridge deployment, configuration, scripts and tests |
| cmd/bridge-admin/ | Bridge administration UI and HTTP service |
| internal/vault/ | Vault integration, including bridge changes |
| internal/cli/ and cmd/ot/ | Upstream CLI with bridge integration |
| internal/, skills/, go.mod, go.sum | Shared upstream build dependencies; not exclusively bridge code |
| .github/workflows/tasknotes-bridge-*.yml | Bridge CI and upstream compatibility |
| CHANGELOG.md, ROADMAP.md, docs/ | Upstream materials, retained for source history and compatibility |

Bridge release versions are independent of OpenTodo versions; see deploy/tasknotes-bridge/VERSION and UPSTREAM_VERSION. The bridge image remains ghcr.io/asraelvudogel/opentodo-tasknotes-bridge.

The source is not yet a standalone repository. Do not remove upstream dependencies without verifying the CLI build and integration tests. Keep upstream license and attribution intact. Publishing is manual after CI while repository cleanup is pending.
