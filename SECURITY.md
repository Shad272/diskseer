# Security and privacy

If a defect could expose sensitive data or alter a drive, report it privately through [GitHub private vulnerability reporting](https://github.com/Shad272/diskseer/security/advisories/new) when available. If private reporting is unavailable, ask the maintainer for a private channel in a minimal issue. Keep sensitive details and personal reports out of public issues.

Include the version, architecture, acquisition path, behavior and a minimal synthetic example. Do not send customer records, a real HTML report or a raw disk snapshot.

## Operating boundaries

- Run with standard privileges unless you choose to request additional firmware access. Diskseer leaves elevation to Windows.
- HTML is a self-contained active document. Only open reports you trust. Import JSON to generate your own report from a sample. Inspect the origin and contents before relying on imported evidence.
- Diskseer has no telemetry service, network listener or automatic upload. Windows, the default browser, backup tools and synced directories have their own policies. Choose a private, local, unsynced folder. Local path checks cannot protect against a concurrent change by another process or detect every sync client.
- Use `--anonymous` to suppress customer details, identifying text and precise timestamps. Measurements, volume letters, topology and file metadata can still identify a system. Delete reports, snapshots and browser history when no longer needed.
- The alpha is unsigned. Check release digests and source provenance. A matching checksum detects a difference from the published bytes. It does not authenticate the publisher. Legacy builds use a historical toolchain and are excluded from the modern preview package.
