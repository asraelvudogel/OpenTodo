## ADDED Requirements

### Requirement: Optional ntfy transport for bridge notifications
The bridge SHALL support independently configured ntfy and Gotify notification providers, both disabled when unconfigured. Each provider SHALL use its own level, privacy filters, delivery retry, persistent incident deduplication and recovery state.

#### Scenario: An operator chooses ntfy
- WHEN the operator configures a valid ntfy server and topic and leaves Gotify disabled
- THEN eligible cycle summaries and incidents SHALL be published to that topic only, with mapped priorities and optional configured authentication.

#### Scenario: A notification service fails
- WHEN one configured provider fails to deliver
- THEN the other configured provider SHALL continue independently and the sync state and health SHALL remain unaffected.

#### Scenario: Operator tests a notification connection
- WHEN an authenticated administrator requests a connection test
- THEN the bridge SHALL send a test message to each configured provider and expose only a result status, not a URL, topic or token.

#### Scenario: Sensitive task details are not opted in
- WHEN titles and field details are disabled
- THEN ntfy SHALL receive only sanitized summaries and incident classifications.
