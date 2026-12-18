<p align="center">
  <img src="assets/diskseer.png" width="104" height="104" alt="Diskseer disk and read head">
</p>

<h1 align="center">Diskseer</h1>
<p align="center">Portable storage diagnostics for Windows · English and Italian · GPL-3.0</p>
<p align="center">
  <a href="https://github.com/Shad272/diskseer/releases">Downloads</a> ·
  <a href="docs/COLLAUDO.it.md">Guida in italiano</a> ·
  <a href="docs/CLI.md">Command reference</a> ·
  <a href="docs/AUDIT.md">Engineering audit</a>
</p>

Diskseer reads the storage information available to Windows, explains which warnings need attention and shows the evidence behind each recommendation. Run it in the terminal or open an offline HTML dashboard with searchable findings and printable reports. It requires no account, installer, background service or network connection.

**2.0.0-alpha.2 is a testing preview.** [Version 1.2.0](https://github.com/Shad272/diskseer/releases/tag/v1.2.0) is the stable release. Review [release notes](docs/RELEASE.md), [changes](CHANGELOG.md) and [security guidance](SECURITY.md) before testing.

![Offline dashboard with sample findings and partial device coverage](assets/dashboard.png)

*The screenshot uses [synthetic data](testdata/alpha-demo.json). The example reports a pending-sector warning on a test hard disk and incomplete coverage on a USB enclosure.*

## Run the alpha

Unzip the portable package to a folder where you can write files and double-click `diskseer.exe`. Choose **Open the dashboard** to see diagnosis, recommended actions and device evidence. The executable starts with your existing Windows privileges. If a device reports **Access denied** and you need its firmware data, choose **Restart as administrator** in the menu or run Diskseer from a terminal you opened as administrator.

| Target | Binary | Alpha support |
| --- | --- | --- |
| Windows 10/11 x64 | `diskseer.exe` | Primary build, tested on Windows 11 x64. |
| Windows 10/11 x86 | `diskseer-32bit.exe` | Tested through WOW64 on a Windows 11 x64 host. |
| Windows on ARM64 | `diskseer-arm64.exe` | Cross-build. Native execution requires verification. |
| Windows 7 SP1 and 8.1 | Historical 1.2.0 legacy builds | The alpha package ships modern builds. Go 1.20.14, required by the optional legacy build script lane, is outside security support. |

The release package includes SHA-256 hashes for the executable files. The alpha binaries are unsigned. Review this package’s checksums and provenance before running them.

## Command line

```powershell
.\diskseer.exe --help
.\diskseer.exe --version
.\diskseer.exe --build-info
.\diskseer.exe --lang it --html diagnosi.html
.\diskseer.exe --gui
.\diskseer.exe --watch --interval 5s --gui
.\diskseer.exe --findings-json
.\diskseer.exe --input snapshot.json --html report.html
```

- `--json` writes the raw snapshot. Existing snapshot fields are retained and `schemaVersion` identifies the format. Use `--findings-json` for severity, findings, source and diagnostic coverage. Its payload has a separate schema version.
- `--input` reads a local snapshot of at most 8 MiB. It does not scan the current computer. The report marks imported data and can also open with `--gui`. Snapshots without `schemaVersion` or using version 1 are accepted. The alpha emits version 2.
- `--diagnostics` reports platform, profile and terminal discovery without acquiring disk health. `--profile` and `--workers` control acquisition. `--ascii` simplifies terminal output. `--terminal` is an explicit opt-in to a different console in non-elevated sessions.
- Diagnostic text and findings JSON use exit codes **0** for no warning or critical finding in the available data, **1** for warnings, **2** for critical findings and **3** for collection, import or output errors. Command-line flag syntax errors use Go’s flag parser exit status. Raw JSON returns 0 after successful collection or import and encoding. A successful exit can accompany incomplete coverage.
- The dashboard uses a local HTML file and the system’s browser association. Search, filters, dark/light modes and printable reports work offline. The browser print dialog can save a PDF where supported. A live report is refreshed while Diskseer runs and remains readable when monitoring stops. Use Ctrl+C to stop monitoring.

### Compare two readings from the same physical drive

```powershell
.\diskseer.exe --json | Set-Content -Encoding utf8 earlier.json
# After a later scan, confirm that the device index still points to the same drive.
.\diskseer.exe --json | Set-Content -Encoding utf8 later.json
.\diskseer.exe --compare earlier.json --input later.json --same-device 0 --lang it
```

The comparison requires chronological, unredacted snapshots and explicit confirmation of physical identity. Diskseer checks that model, capacity, transport and acquisition source match. Device indexes can change or be recycled, and two drives can share the same model and capacity. The report shows raw changes when a counter is comparable. It skips absent or saturated values. ATA attribute meanings depend on the vendor and model. Use `--json` with comparison for its machine-readable schema. Retain or delete the snapshots yourself.

### Privacy and storage

Diskseer performs local collection and diagnosis, without an account, telemetry, a listening socket or a background service. It reads Windows inventory and firmware health. It does not perform repair commands, change SMART settings or run drive stress tests.

A normal scan keeps its data in memory. Reports and export files are written when requested. Settings are stored in `%APPDATA%\diskseer\settings.json`. A browser can keep local navigation history or preferences under its usual settings. `--anonymous` and the menu export redact identifying text and precise timestamps from the contents and generated file names. Detailed measurements, capacity, drive letters and configuration can still allow indirect identification. The operating system manages file timestamps. Review exports before sharing. HTML reports may carry technician and customer data if you enter them.

## Acquisition and interpretation

Diskseer uses Windows PowerShell for storage inventory and platform information and calls Windows storage APIs directly for device health. It can read NVMe health log page 02h, ATA SMART attributes on supported SATA devices and ATA SMART over supported SAT bridges. Windows, firmware, USB bridges and controller drivers decide what a particular device exposes. RAID, Storage Spaces, virtual devices and many USB enclosures provide inventory with limited or absent direct telemetry.

The deterministic rule engine treats findings and direct coverage as separate fields. An NVMe critical-warning bit can describe a current condition. Media error, CRC transfer and unexpected power loss counters describe past observations, while two comparable snapshots can show a change. Percentage Used estimates consumed endurance. File-system status comes from Windows and is not inferred from shutdown counters. An unavailable reading is represented independently of a zero value.

`internal/collect` acquires and normalizes data, `internal/model` defines snapshots, `internal/rules` interprets evidence, and `internal/report` renders the terminal and dashboard. Terminal selection, settings, resource profiles, privilege handling and safe file replacement are kept in their own packages.

## Build and test

Use a supported Go toolchain for modern Windows. This preview was tested with Go 1.27.5. The project has no third-party Go modules. JavaScript and PowerShell tests use Node.js and PowerShell.

```powershell
go test ./...
go vet ./...
node --test tools/report-ui.test.cjs
pwsh -NoProfile -File tools/test-probe.ps1
pwsh -NoProfile -File tools/test-terminal-discovery.ps1
$revision = git rev-parse HEAD
pwsh -NoProfile -File tools/build.ps1 -Edition modern -Revision $revision
pwsh -NoProfile -File tools/smoke.ps1 -Executable dist/diskseer.exe -OutputDirectory .diskseer-work/smoke
pwsh -NoProfile -File tools/package.ps1 -Revision $revision
```

The local build script produces architecture-specific executables and SHA-256 hashes in `dist`. Use a clean checkout when recording a revision or creating a ZIP. The smoke test uses synthetic input by default. Its optional `-Inventory` switch performs a real standard-user scan. `testdata/alpha-demo.json` is synthetic and can be opened via `--input`. Its alerts describe the fixture.

## Documentation

- [Command modes, exit codes, JSON formats and comparisons](docs/CLI.md)
- [Guida italiana e scenari di collaudo](docs/COLLAUDO.it.md)
- [Architecture, audit results, evidence sources and known limitations](docs/AUDIT.md)
- [Privacy, reporting and disclosure](SECURITY.md)
- [Logo files and resource build](docs/BRANDING.md)

## License

Diskseer is licensed under [GPL-3.0](LICENSE).
