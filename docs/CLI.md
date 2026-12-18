# Command reference

Run commands in PowerShell from a writable local folder. `--help` lists the flags compiled into your copy. A double click opens the interactive menu. No arguments are needed.

## Scans and reports

```powershell
.\diskseer.exe --direct --no-elevate --lang en
.\diskseer.exe --gui --html report.html
.\diskseer.exe --anonymous --watch --gui --interval 5s
.\diskseer.exe --input testdata/alpha-demo.json --findings-json
```

| Flags | Meaning |
| --- | --- |
| `--direct`, `--no-elevate`, `--menu` | Stay in the current terminal, start with existing privileges, or request the interactive menu. Automatic elevation is disabled. A process started as administrator remains elevated. |
| `--lang en` or `--lang it`, `--no-color`, `--ascii`, `--unicode` | Control report language, ANSI color and terminal character handling. Select a single character mode. |
| `--terminal direct` | The default. Other preferences are `auto`, `wt`, `pwsh`, `powershell` and `cmd`. Redirection, elevated sessions and child processes constrain relaunch. |
| `--profile auto`, `--workers 0` | Adaptive collection. Alternatives are `conservative`, `balanced` and `fast`. Request 1–4 workers subject to memory and CPU limits. |
| `--gui`, `--html path.html` | Save and open the dashboard, or save to an explicit local file. Existing HTML at the chosen path is replaced. Use a new name to retain a report. A generated name goes in the configured folder or beside the executable. |
| `--watch`, `--interval 3s` | Refresh direct readings and user-available free space. Minimum interval is 1 s. The browser pause control pauses display refresh only. Ctrl+C ends collection. |
| `--technician`, `--customer`, `--contact` | Optional HTML report text. Use settings for sensitive text to avoid shell history. Remove saved values after use. |
| `--anonymous` | Redact identifying text and precise times in rendered and exported results. Measurements are retained. Review the [privacy notes](../SECURITY.md). |
| `--input path.json` | Process one snapshot offline. No current storage scan. Cannot be combined with watch, menu or diagnostics. |
| `--version`, `--build-info`, `--diagnostics` | Print version, JSON build metadata or capabilities and terminal discovery. None requests drive health. |

Use one JSON mode at a time. JSON outputs go to stdout. Errors go to stderr. For predictable UTF-8 output use PowerShell 7 or an explicit UTF-8 encoding. Never redirect output back to an input file. A shell can truncate that file before Diskseer starts.

## Machine-readable results

| Command | Schema version | Contract |
| --- | --- | --- |
| `--json` | 2 | Snapshot with `time`, `system`, `disks`, `volumes` and optional measurements. Raw availability describes acquisition. Optional counters can be absent. Zero volume size means unavailable space readings. |
| `--findings-json` | 2 | `severity`, `incompleteCoverage`, `redacted`, `devices[]` and `findings[]`. Each finding has a lowercase severity, area, target, title, detail and action. Evidence, source, observation, confidence, device index and limitation are conditional. |
| `--compare old.json --input new.json --same-device 0 --json` | 1 | Device index, earlier and later timestamps, source and an array of counter names, values before and after, and change directions. |

Snapshot import accepts an absent version, version 1 or version 2. It requires a system object, disks and volumes. The byte limit is 8 MiB. Duplicate fields, terminal control characters and unsafe drive letters are rejected. The decoder also caps depth at 32, entries per collection at 4,096 and individual strings at 16 KiB. See [the synthetic snapshot](../testdata/alpha-demo.json).

Use `ok`, `info`, `warn` and `critical` for severity. A device's derived coverage is one of `verified`, `partial`, `unverified`, `unsupported`, `access_denied`, `invalid_response`, `temporary_error` and `stale`. Check coverage separately, even at exit 0. Use a JSON reader that preserves unsigned 64-bit integers. Counters beyond the representable range are flagged in `saturatedCounters`.

| Exit | Meaning |
| --- | --- |
| 0 | No warning or critical finding in available data, or a successful raw export, comparison or utility command. |
| 1 | One or more warnings. |
| 2 | Critical finding. The Go flag parser also returns 2 for malformed flag syntax. Check for a valid result before interpreting it. |
| 3 | Invalid option combination, import, acquisition, output or launch error. |

## Comparing readings

```powershell
.\diskseer.exe --json | Set-Content -Encoding utf8 old.json
# Run the next command after a later observation.
.\diskseer.exe --json | Set-Content -Encoding utf8 new.json
.\diskseer.exe --compare old.json --input new.json --same-device 0 --json
```

Confirm the physical drive yourself first. Disk indexes may change. The program requires chronological, unredacted snapshots and consistent device metadata. Matching model and capacity cannot distinguish identical devices. NVMe comparisons cover media errors, unsafe shutdowns and percentage used. ATA raw attributes 5, 197, 198 and 199 are compared only when present and unambiguous. Saturated readings are omitted. A decrease may indicate a reset, replacement or changed recording method. Diskseer keeps no automatic history.
