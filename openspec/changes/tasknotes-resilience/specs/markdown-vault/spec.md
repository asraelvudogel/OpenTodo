## ADDED Requirements
### Requirement: Bridge incident containment and alerts
The bridge SHALL hold invalid tracked TaskNote identities without deleting, unlinking or creating replacement tasks, while syncing independently safe notes. It SHALL preserve the merge base and automatically release a hold on unambiguous recovery. The journal and deletion guards remain in force.

#### Scenario: Temporarily invalid tracked file
- WHEN a tracked file cannot be classified or loses its ID
- THEN its bytes and task identity are retained, its previous merge base remains available, unrelated notes can sync and health reports the hold
- WHEN the same path again contains the unique matching task identity (or a safe unique move is detected)
- THEN the normal three-way merge resumes

#### Scenario: Optional Gotify incident delivery
- WHEN an operator configures a Gotify application token and base URL and a sync incident occurs
- THEN the bridge sends a bounded, sanitized alert, suppresses repeats and sends recovery after successful sync; notification delivery failure does not block sync.
