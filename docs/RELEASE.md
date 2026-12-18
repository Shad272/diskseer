## Diskseer 2.0.0-alpha.2 for Windows

This preview is for testing. Version 1.2.0 remains the stable release. The executables are unsigned.

- **diskseer.exe** runs on x64 Windows. Use **diskseer-32bit.exe** for x86 and **diskseer-arm64.exe** for Windows on Arm. Native ARM64 testing is pending.
- **Diskseer-2.0.0-alpha.2.zip** includes all three executables, usage instructions, a synthetic sample and the audit. Compare its SHA-256 digest with **SHA256SUMS.txt**.
- Start with `diskseer.exe --direct --gui` for a local scan or `diskseer.exe --input testdata/alpha-demo.json --gui` for a synthetic case. The sample intentionally reports a critical finding.
- **Novità per il collaudo** — Avvia `diskseer.exe --lang it --direct --gui` per aprire il referto in italiano. Leggi la [guida al collaudo](https://github.com/Shad272/diskseer/blob/main/docs/COLLAUDO.it.md).

### Changes since 1.2.0

A new offline dashboard prioritizes actions, reports exactly which telemetry is available and keeps evidence visible in print. The new icon appears in all Windows builds. Import and comparison operate on local snapshots. Collection now checks device and volume identity during live monitoring, handles partial Windows inventories and distinguishes access denial from a successful read.

### Limits

A clean result covers only the measurements Diskseer could read. Some controllers and bridges restrict access. Monitoring reuses the initial filesystem status. Start a fresh scan after connecting, removing or repairing a device. Preserve and verify important files before interventions. Diskseer runs no repair command. Normal reports can contain identifying information.

See the [audit](https://github.com/Shad272/diskseer/blob/main/docs/AUDIT.md) and [command reference](https://github.com/Shad272/diskseer/blob/main/docs/CLI.md).
