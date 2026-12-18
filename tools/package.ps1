# Package an explicit set of public files. The input directory may also hold
# private test reports, so never zip it recursively.
param(
    [Parameter(Mandatory)][string]$Revision,
    [string]$BinaryDirectory = 'dist',
    [string]$OutputDirectory = 'dist'
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$bin = (Resolve-Path -LiteralPath $BinaryDirectory).Path
$out = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$version = [regex]::Match((Get-Content -Raw -LiteralPath "$root/main.go"), '(?m)^const version = "([0-9a-z.-]+)"').Groups[1].Value
if (!$version -or $Revision -notmatch '^[0-9a-f]{40}$') { throw 'Invalid version or revision.' }
$head = & git -C $root rev-parse --verify HEAD
if ($LASTEXITCODE -ne 0 -or $head -ne $Revision) { throw 'Revision does not match the current checkout.' }
$dirty = & git -C $root status --porcelain --untracked-files=normal
if ($LASTEXITCODE -ne 0 -or $dirty) { throw 'Packaging requires a clean working tree.' }
$name = "Diskseer-$version"
$package = Join-Path $out $name
$archive = "$package.zip"
if ((Test-Path -LiteralPath $package) -or (Test-Path -LiteralPath $archive)) {
    throw 'Package already exists. Choose a new output directory.'
}
$files = @('diskseer.exe','diskseer-32bit.exe','diskseer-arm64.exe')
$machines = @(0x8664,0x14c,0xaa64)
for ($i=0; $i -lt $files.Count; $i++) {
    $data = [IO.File]::ReadAllBytes((Join-Path $bin $files[$i]))
    $pe = [BitConverter]::ToInt32($data, 0x3c)
    if ([BitConverter]::ToUInt32($data,$pe) -ne 0x4550 -or [BitConverter]::ToUInt16($data,$pe+4) -ne $machines[$i]) { throw "PE architecture mismatch for $($files[$i])" }
    $text = [Text.Encoding]::ASCII.GetString($data)
    if (!$text.Contains($Revision) -or !$text.Contains($version) -or !$text.Contains('.rsrc')) { throw "Resource or provenance missing from $($files[$i])" }
}
$info = (& (Join-Path $bin $files[0]) --build-info) | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or $info.revision -ne $Revision -or $info.version -ne $version -or $info.arch -ne 'amd64') { throw 'Build information does not match the requested release.' }

[void](New-Item -ItemType Directory -Path "$package/docs" -Force)
[void](New-Item -ItemType Directory -Path "$package/assets" -Force)
[void](New-Item -ItemType Directory -Path "$package/testdata" -Force)
foreach ($file in $files) { Copy-Item -LiteralPath (Join-Path $bin $file) -Destination $package }
foreach ($file in 'README.md','CHANGELOG.md','LICENSE','SECURITY.md','docs/AUDIT.md','docs/CLI.md','docs/COLLAUDO.it.md','docs/BRANDING.md','docs/RELEASE.md','assets/diskseer.png','assets/dashboard.png','testdata/alpha-demo.json') {
    Copy-Item -LiteralPath (Join-Path $root $file) -Destination (Join-Path $package $file)
}
$info | ConvertTo-Json | Set-Content -Encoding ascii -LiteralPath "$package/BUILD-INFO.json"
$hashes = foreach ($file in $files) {
    (Get-FileHash -LiteralPath "$package/$file" -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + $file
}
$hashes | Set-Content -Encoding ascii -LiteralPath "$package/SHA256SUMS.txt"
Compress-Archive -LiteralPath $package -DestinationPath $archive -CompressionLevel Optimal
$hashes += (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant() + '  ' + "$name.zip"
$hashes | Set-Content -Encoding ascii -LiteralPath (Join-Path $out 'SHA256SUMS.txt')
Write-Output "Packaged $archive"
