## ADDED Requirements
### Requirement: WebDAV read compatibility and conditional mutation
The bridge SHALL read valid resources even if their HTTP ETag is weak or absent. A strong WebDAV getetag MAY be used after independently observing it before and after the content read. The bridge SHALL never remove W/ from a weak tag or mutate an existing resource without a verified matching strong validator and conditional request.
#### Scenario: Settings behind a transforming proxy
- WHEN a valid TaskNotes settings response has a weak or missing ETag
- THEN the settings are read and their bytes are checked again before push.
#### Scenario: Unsafe or changed validator
- WHEN an existing resource cannot be confirmed with a matching strong validator
- THEN the bridge sends no PUT or DELETE for it and preserves any pending journal.
