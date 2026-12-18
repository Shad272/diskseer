param(
    [ValidateSet('modern','legacy','all')][string]$Edition = 'modern',
    [string]$Go = 'go',
    [string]$LegacyGo = '',
    [string]$OutputDirectory = 'dist',
    [ValidateSet('amd64','386','arm64')][string[]]$Architecture = @('amd64','386','arm64'),
    [string]$Revision = ''
)
# No downloads, remote Git operations or global environment changes.
$ErrorActionPreference = 'Stop'
$root = Split-Path (Split-Path $MyInvocation.MyCommand.Path -Parent) -Parent
$oldLocation = Get-Location
$saved = @{}
foreach ($key in @('GOOS','GOARCH','GOAMD64','GO386','CGO_ENABLED','GOTOOLCHAIN','GOPROXY','GOWORK','GOFLAGS')) { $saved[$key]=[Environment]::GetEnvironmentVariable($key,'Process') }
try {
    Set-Location -LiteralPath $root
    $destination = [IO.Path]::GetFullPath($ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory))
    [void](New-Item -ItemType Directory -Path $destination -Force)
    $env:GOOS='windows'; $env:GOAMD64='v1'; $env:GO386='softfloat'; $env:CGO_ENABLED='0'; $env:GOTOOLCHAIN='local'
    $env:GOPROXY='off'; $env:GOWORK='off'; $env:GOFLAGS=''
    if ($Revision -and $Revision -notmatch '^[0-9a-fA-F]{40}$') { throw 'Revision must be a full Git commit hash.' }
    if ($Revision) {
        $source = & git rev-parse --verify HEAD
        if ($LASTEXITCODE -ne 0 -or $source -ne $Revision) { throw 'The specified revision does not match HEAD.' }
        $status = & git status --porcelain --untracked-files=normal
        if ($LASTEXITCODE -ne 0 -or $status) { throw 'A build with a recorded revision requires a clean tree.' }
    }
    $flags = '-s -w'
    if ($Revision) { $flags += ' -X main.buildRevision=' + $Revision }
    $lanes = @()
    if ($Edition -eq 'modern' -or $Edition -eq 'all') { $lanes += @{Name='modern'; Compiler=$Go; Architectures=$Architecture} }
    if ($Edition -eq 'legacy' -or $Edition -eq 'all') {
        if (!$LegacyGo) { throw 'Legacy builds require -LegacyGo pointing to the official Go 1.20.14 compiler. No toolchains are downloaded automatically.' }
        $legacyVersion = & $LegacyGo version
        if ($LASTEXITCODE -ne 0 -or $legacyVersion -notmatch 'go1\.20\.14 ') { throw 'Windows 7/8.1 builds must use Go 1.20.14, not a newer runtime.' }
        $lanes += @{Name='legacy'; Compiler=$LegacyGo; Architectures=@($Architecture | Where-Object { $_ -ne 'arm64' })}
    }
    # Same names as the release page (.github/workflows/build.yml): the file name
    # tells people which Windows it is for, and diskseer.exe is the default one.
    $names = @{
        'modern-amd64' = 'diskseer.exe'
        'modern-386'   = 'diskseer-32bit.exe'
        'modern-arm64' = 'diskseer-arm64.exe'
        'legacy-amd64' = 'diskseer-windows7-8.exe'
        'legacy-386'   = 'diskseer-windows7-8-32bit.exe'
    }
    $checksums = @()
    foreach ($lane in $lanes) {
        foreach ($arch in $lane.Architectures) {
            $env:GOARCH=$arch
            $name=$names[$lane.Name+'-'+$arch]
            $output=Join-Path $destination $name
            & $lane.Compiler build -mod=readonly -trimpath -buildvcs=false -ldflags $flags -o $output .
            if ($LASTEXITCODE -ne 0) { throw ('Build failed: '+$name) }
            $stream=[IO.File]::OpenRead($output)
            $sha=[Security.Cryptography.SHA256]::Create()
            try { $hash=([BitConverter]::ToString($sha.ComputeHash($stream))).Replace('-','').ToLowerInvariant() }
            finally { $stream.Dispose(); $sha.Dispose() }
            $checksums += ($hash+'  '+$name)
            Write-Output ('Built '+$name)
        }
    }
    [IO.File]::WriteAllLines((Join-Path $destination ('SHA256SUMS-'+$Edition+'.txt')), [string[]]$checksums)
} finally {
    foreach ($key in $saved.Keys) { [Environment]::SetEnvironmentVariable($key,$saved[$key],'Process') }
    Set-Location -LiteralPath $oldLocation.Path
}
