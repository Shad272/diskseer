# Changelog

## 2.0.0-alpha.2

- Added the new disk and read head logo to the report, favicon, terminal and x64, x86 and ARM64 executable resources.
- Fixed volume identity reuse in live mode, merged partial provider results and separated Windows disk numbers from provider IDs. A missing space reading stays unknown.
- Preserved urgent filesystem warnings in combined and redacted statuses. Removed letter-specific repair commands from imported recommendations.
- Improved the dashboard's action targets, keyboard behavior, filter restoration and print coverage. Clarified earlier readings and saturated counters.
- Hardened offline snapshot import, local export destinations, saved settings and shell discovery. Moved new test captures outside version control.
- Findings JSON schema 2 uses lowercase field names, severity strings and an optional limitation flag. Raw snapshot schema 2 and comparison schema 1 remain separate.
- Added release packaging, a bilingual test guide, audit results and updated security guidance.

## 2.0.0-alpha.1 · local preview

- Added a responsive offline dashboard with diagnostic actions, source and confidence labels, device coverage, SMART/NVMe details, bilingual navigation, print styling and live updates.
- Revised ATA, NVMe and Windows rules to distinguish current signals from historical observations and show the limits of each interpretation. Removed linear failure-date forecasts and inferred causal links between unrelated observations.
- Hardened Windows device response parsing and made missing, denied, unsupported, invalid and temporary readings visible. Live collection avoids presenting unavailable direct data as a successful current reading.
- Added local snapshot import, explicit schemas for snapshots and findings JSON, and manual comparison of counters across two snapshots of the same confirmed device.
- Moved privilege escalation behind an explicit menu action. Extended diagnostic export redaction and removed customer and technician details from redacted HTML.
- Added a modern portable build with SHA-256 checksums and source provenance. The local alpha omits historical Windows 7 and 8.1 executables.
