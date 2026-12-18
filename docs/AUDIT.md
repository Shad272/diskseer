# Engineering audit · 2.0.0-alpha.2

The review covers the Windows executable, collectors, rules, renderers, data exchange, build scripts and release tooling. The reference is [v1.2.0](https://github.com/Shad272/diskseer/tree/4a1d33799737046da5943791ae83ff9a55c63325). Earlier work on the [dashboard](https://github.com/Shad272/diskseer/pull/1), [Windows compatibility](https://github.com/Shad272/diskseer/pull/2) and [launcher stability](https://github.com/Shad272/diskseer/pull/3) was already present in that baseline.

The design retains the Go standard library, a bounded Windows inventory query and a self-contained HTML report. These choices preserve portability and allow offline testing. The changes concentrate on measurement quality, diagnostic interpretation and the boundaries where untrusted data enters the process.

## Review and fixes

| Area | Risk and response |
| --- | --- |
| `collect` | A provider identifier can differ from the Windows disk number. Match physical disks by Windows number and merge missing inventory using WMI. Bound provider output. Validate response descriptors, offsets, identifiers, lengths and SMART fields. The SAT alternatives share a timeout budget. |
| Live acquisition | A removable volume can be replaced while its letter stays the same. Check the mount GUID across refresh, query space by identity and discard the old filesystem state on mismatch. Direct drive refresh checks device identity when available. Transient errors retain clearly marked previous evidence. |
| `model` and import | Redaction uses allowlisted values and excludes local identity handles. Preserve recognized volume warnings within multiple status values. Reject ambiguous JSON keys, excessive expansion and unsafe terminal text. Missing raw readings cannot silently become successful zero values. |
| `rules` | Separate severity and coverage. Distinguish current signals, lifetime counters and information gaps. Limit confidence for vendor-specific interpretations. Reject contradictory firmware data while retaining independent provider warnings. Preserve the most urgent repair request. Never construct repair commands tied to a saved drive letter. |
| `report` and `i18n` | Show device or volume targets in the action list. Mark partial coverage, previous readings and imports. Preserve evidence in print and suspend automatic browser refresh during keyboard or detail interaction. Use GiB for binary capacities. English and Italian are selected at rendering time. |
| `gui`, `safefile` and `settings` | Allow local HTML output, reject redirected paths, network shares, reserved names and alternate streams. Check the input and destination for collisions. Write to a temporary file before replacement. Bound settings reads and recover from invalid saved performance options. |
| `terminal`, `platform` and `elevate` | Keep relaunch opt-in, separate arguments from shell source, reject elevated handoff, load built-in shells and ShellExecute from Windows system paths. Keep optional Windows Terminal and PowerShell 7 discovery. |
| `tuning` | Retain conservative limits for low-memory systems, x86 and HDD workloads. Worker count has a hard ceiling. Driver calls can still exceed user-mode expectations. |
| CLI and tools | Validate incompatible flags and empty snapshot paths. Preserve regular CLI exit codes. Keep new captures out of tracked fixtures. Verify the executable machine types and source revision when packaging. Embed the icon on all three modern architectures. |

## Interpreting signals

- Windows [volume status](https://learn.microsoft.com/en-us/windows-hardware/drivers/storage/msft-volume) and direct firmware health describe different layers. Check the volume identity and keep a verified copy of important files before intervention.
- NVMe [health log](https://learn.microsoft.com/en-us/windows/win32/api/nvme/ns-nvme-nvme_health_info_log) warnings, lifetime error counts and estimated endurance have different meanings. A percentage-used value of 255 is saturated. The comparison omits it. See the [NVM Express specifications](https://nvmexpress.org/specifications/).
- SMART attribute semantics vary by model. A historical CRC count justifies observing changes and checking the connection. It cannot prove a particular cable is currently defective. [smartctl](https://github.com/smartmontools/smartmontools/blob/main/src/smartctl.8.in) documents model-specific interpretation. [Fleet research](https://research.google/pubs/failure-trends-in-a-large-disk-drive-population/) illustrates the limits of individual failure prediction.
- Generic USB, RAID and virtual devices can hide telemetry. Consult the manufacturer's tools if coverage is incomplete. Windows [device identity](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntddstor/ns-ntddstor-_storage_device_number_ex), [mount identity](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-getvolumenameforvolumemountpointw) and [SCSI pass-through](https://learn.microsoft.com/en-us/windows-hardware/drivers/ddi/ntddscsi/ni-ntddscsi-ioctl_scsi_pass_through) depend on the driver stack.

## Verification

The local Windows 11 x64 run used Go 1.27.5. Unit tests passed on amd64 and x86 under WOW64. The race detector passed on amd64. Static analysis passed on amd64 and arm64. Rule coverage was 84.8%, report coverage 85.8% and collection coverage 35.1%. Coverage describes executed statements. Hardware-dependent paths need further field testing.

Eight JavaScript tests exercised filters, search, live behavior, storage denial, accessibility and printing. PowerShell tests used simulated inventory and terminal discovery. A native test exercised hidden cmd and Windows PowerShell handoff without elevation. Two short fuzz runs exercised SMART and NVMe parsers. The repository preview uses the synthetic fixture exclusively.

```powershell
go test ./... -count=1 -cover
go vet ./...
# The race detector on Windows needs a compatible C compiler.
go test -race ./... -count=1
go test ./internal/collect -run '^$' -fuzz '^FuzzSMARTResponse$' -fuzztime 7s -parallel 2
go test ./internal/collect -run '^$' -fuzz '^FuzzNVMeResponse$' -fuzztime 7s -parallel 2
$env:DISKSEER_LAUNCH_TESTS = '1'
go test ./internal/terminal -run TestRealShell -count=1 -timeout=120s
Remove-Item Env:DISKSEER_LAUNCH_TESTS
node --test tools/report-ui.test.cjs
pwsh -NoProfile -File tools/test-probe.ps1
pwsh -NoProfile -File tools/test-terminal-discovery.ps1
```

## Remaining limits

Native Windows ARM64 and x86, older Windows versions, elevated access, hot-plug behavior on physical bridges, RAID, Storage Spaces and unusual controller firmware require dedicated testing. Live mode refreshes counters and free space, leaving the initial filesystem status until a new full inventory. Synchronous device requests depend on driver completion. The local-path checks are a preflight and cannot prevent a concurrent path replacement. Redaction reduces identifiability and leaves measurement fingerprints. The builds are unsigned. This review does not certify drive safety.
