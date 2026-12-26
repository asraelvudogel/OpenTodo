# Design

Share the existing cycle summary and persistent incident policy between providers. A configured Gotify URL enables Gotify; a configured ntfy server URL and topic enable ntfy. Configure either or both independently. Each provider has its own level, title/field opt-in, recovery state, retry and reminder policy. Preserve the existing Gotify state file and credential fingerprint format.

Use ntfy's root JSON publish endpoint with optional Bearer authentication, bounded message size, and priorities mapped to 1–5. Read mounted token files preferentially. No new dependencies, network destinations, redirect following, or task data changes. Tokens and endpoints remain Docker-only; the existing settings group and connection status expose only non-secret options. A failed notification can neither prevent synchronization nor change health. Use the existing administration layout.
