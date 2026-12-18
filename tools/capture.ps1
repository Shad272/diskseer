<#
.SYNOPSIS
    Salva uno snapshot locale in .diskseer-work/captures, escluso da Git.
.DESCRIPTION
    Rimuove identificativi e orari per impostazione predefinita. Misure,
    configurazione e lettere dei volumi possono comunque identificare il PC.
    Verifica manualmente il contenuto prima di condividerlo.
.EXAMPLE
    .\tools\capture.ps1 -Name esempio -Executable .\dist\diskseer.exe
#>
param(
    [ValidatePattern('^[a-zA-Z0-9][a-zA-Z0-9_-]{0,80}$')]
    [string]$Name = ('snapshot-' + (Get-Date -Format 'yyyyMMdd-HHmmss')),
    [string]$Executable = (Join-Path (Split-Path -Parent $PSScriptRoot) 'diskseer.exe'),
    [switch]$ConDatiIdentificativi
)

$ErrorActionPreference = 'Stop'
if ($Name -match '^(CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])$') { throw 'Nome riservato da Windows.' }
$exe = (Resolve-Path -LiteralPath $Executable).Path
$dir = Join-Path (Split-Path -Parent $PSScriptRoot) '.diskseer-work\captures'
[void](New-Item -ItemType Directory -Path $dir -Force)
$out = Join-Path $dir "$Name.json"
if (Test-Path -LiteralPath $out) { throw 'Nome gia presente. Scegli un nome diverso.' }

$options = @('--direct','--no-elevate','--json')
if (!$ConDatiIdentificativi) { $options += '--anonymous' }
$old = [Console]::OutputEncoding
try {
    [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
    $json = & $exe @options | Out-String
    if ($LASTEXITCODE -ne 0) { throw 'Acquisizione fallita.' }
} finally { [Console]::OutputEncoding = $old }
$snapshot = $json | ConvertFrom-Json
if ($snapshot.schemaVersion -ne 2 -or (!$ConDatiIdentificativi -and !$snapshot.redacted)) {
    throw 'Formato o protezione degli identificativi non verificati.'
}
$bytes = [Text.Encoding]::UTF8.GetBytes($json)
$file = [IO.File]::Open($out, 'CreateNew', 'Write', 'None')
try { $file.Write($bytes, 0, $bytes.Length) } finally { $file.Dispose() }
Write-Output "Snapshot locale salvato in $out"
