# TaskNotes Bridge 0.1.7
Replace the daily mandatory server version pin with a configurable compatibility gate. The bridge owns its CLI binary; the official server's internal CLI is not used. Detect the actual local CLI hash and authenticated server version, validate the CLI/Sync API contract, and stop before publishing the pending journal or starting a sync on a failed check.
