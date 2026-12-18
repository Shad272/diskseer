param(
    [Parameter(Mandatory)][string]$Executable,
    [Parameter(Mandatory)][string]$OutputDirectory,
    [switch]$Inventory
)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = Split-Path $PSScriptRoot -Parent
$exe = (Resolve-Path -LiteralPath $Executable).Path
[void](New-Item -ItemType Directory -Force -Path $OutputDirectory)
$out = (Resolve-Path -LiteralPath $OutputDirectory).Path
$fixture = Join-Path $root 'testdata/alpha-demo.json'
$html = Join-Path $out 'dashboard.html'

function Assert($Condition, [string]$Message) {
    if (!$Condition) { throw $Message }
}

$version = & $exe --version
$expectedVersion = [regex]::Match((Get-Content -Raw -LiteralPath (Join-Path $root 'main.go')), '(?m)^const version = "([^"]+)"').Groups[1].Value
Assert ($LASTEXITCODE -eq 0 -and $expectedVersion -and $version.StartsWith("diskseer $expectedVersion ")) 'Version check failed.'
$build = (& $exe --build-info) | ConvertFrom-Json
Assert ($LASTEXITCODE -eq 0 -and $build.os -eq 'windows' -and $build.revision -match '^[a-f0-9]{40}$') 'Build provenance missing.'
Write-Output ("PASS version and provenance ({0}, {1})" -f $build.arch,$build.revision)

$findings = (& $exe --input $fixture --findings-json) | ConvertFrom-Json
Assert ($LASTEXITCODE -eq 2 -and $findings.schemaVersion -eq 2 -and $findings.incompleteCoverage -and $findings.severity -eq 'critical') 'Fixture result or coverage changed.'
Assert (@($findings.findings | Where-Object severity -eq 'critical').Count -eq 1) 'Finding severities are missing.'
Assert (@($findings.devices | Where-Object { $_.availability -eq 'unsupported' }).Count -eq 1) 'Unsupported device coverage missing.'
$null = & $exe --input $fixture --html $html --anonymous --lang it --technician 'SYNTHETIC-PRIVACY-MARKER'
Assert ($LASTEXITCODE -eq 2 -and (Test-Path -LiteralPath $html)) 'Offline dashboard generation failed.'
$page = Get-Content -Raw -LiteralPath $html
Assert ($page -match 'Content-Security-Policy' -and $page -notmatch 'SYNTHETIC-PRIVACY-MARKER|Fixture NVMe 1 TB') 'CSP or dashboard redaction check failed.'
Write-Output 'PASS synthetic findings, HTML export and identity redaction'

$bad = Join-Path $out 'invalid.json'
'{"system":{}}' | Set-Content -Encoding utf8 -LiteralPath $bad
$null = & $exe --input $bad --json 2>$null
Assert ($LASTEXITCODE -eq 3) 'Malformed snapshot was accepted.'
& $exe --help 2>$null | Out-Null
Assert ($LASTEXITCODE -eq 0) 'Help command failed.'
$null = & $exe '--input=' --json 2>$null
Assert ($LASTEXITCODE -eq 3) 'Empty input must not fall through to hardware collection.'
$null = & $exe --input $fixture --html $bad 2>$null
Assert ($LASTEXITCODE -eq 3 -and (Get-Content -Raw -LiteralPath $bad).Trim() -eq '{"system":{}}') 'HTML export overwrote a non-HTML file.'
Write-Output 'PASS invalid snapshot, destination guards and help'

$earlierPath = Join-Path $out 'earlier.json'
$earlier = Get-Content -Raw -LiteralPath $fixture | ConvertFrom-Json
$earlier.time = '2026-01-01T10:00:00Z'
($earlier.disks[1].smart.attributes | Where-Object id -eq 199).raw = 7
$earlier | ConvertTo-Json -Depth 12 | Set-Content -Encoding utf8 -LiteralPath $earlierPath
$comparison = (& $exe --compare $earlierPath --input $fixture --same-device 1 --json) | ConvertFrom-Json
$crc = $comparison.counters | Where-Object counter -eq attribute199
Assert ($LASTEXITCODE -eq 0 -and $crc.before -eq 7 -and $crc.after -eq 10 -and $crc.change -eq 'increased') 'Snapshot comparison failed.'
Write-Output 'PASS counter comparison with device confirmation'

if ($Inventory) {
    $watch = [Diagnostics.Stopwatch]::StartNew()
    $snapshot = (& $exe --no-elevate --anonymous --json) | ConvertFrom-Json
    $watch.Stop()
    Assert ($LASTEXITCODE -eq 0 -and $snapshot.schemaVersion -eq 2 -and $snapshot.redacted -and !$snapshot.elevated) 'Unprivileged inventory failed.'
    Assert ($snapshot.disks.Count -gt 0 -and $snapshot.volumes.Count -gt 0) 'Host has no enumerated disks or volumes.'
    Write-Output ("PASS unprivileged inventory (disks={0}, volumes={1}, elapsed={2} ms)" -f $snapshot.disks.Count,$snapshot.volumes.Count,$watch.ElapsedMilliseconds)
    $menu = '4','0' | & $exe --menu --no-elevate --anonymous --lang en --ascii
    Assert ($LASTEXITCODE -in 0,1,2 -and ($menu -match 'Open the dashboard') -and ($menu -match 'DRIVE DETAILS')) 'Menu navigation or shutdown failed.'
    Write-Output 'PASS menu navigation, drive details and normal exit'
}
