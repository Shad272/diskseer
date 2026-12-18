# Tests use mocked providers, never the host's disk inventory.
$ErrorActionPreference = 'Stop'
$probe = Join-Path (Split-Path $PSScriptRoot -Parent) 'internal\collect\probe_windows.ps1'
$source = [IO.File]::ReadAllText($probe)
$functions = $source.Substring(0, $source.IndexOf('$elevated ='))
. ([scriptblock]::Create($functions))
$sample = @{text="Virgolette `" slash \ tab`t newline`n è 日本語"; empty=@(); single=@(1); null=$null; yes=$true; number=[uint64]9007199254740991}
$encoded = Write-Json $sample
$decoded = $encoded | ConvertFrom-Json
if ($decoded.text -ne $sample.text -or $decoded.empty.Count -ne 0 -or $decoded.single.Count -ne 1 -or $decoded.number -ne $sample.number -or $decoded.yes -ne $true) { throw 'Legacy JSON round-trip failed' }

$env:DISKSEER_LEGACY = '1'
$json = & {
    function Get-WmiObject {
        param($Class, $Namespace, $Query, $ErrorAction)
        if ($Query) { return [pscustomobject]@{DiskIndex=0} }
        switch ($Class) {
            'Win32_ComputerSystem' { [pscustomobject]@{Manufacturer='TEST'; Model='LEGACY'; NumberOfLogicalProcessors=2; TotalPhysicalMemory=2147483648} }
            'Win32_OperatingSystem' { [pscustomobject]@{Caption='Windows 7'; Version='6.1.7601'; LastBootUpTime='20260913080000.000000+000'} }
            'Win32_Processor' { [pscustomobject]@{Name='TEST CPU'; NumberOfCores=2} }
            'Win32_SystemEnclosure' { [pscustomobject]@{ChassisTypes=@(3)} }
            'Win32_DiskDrive' { [pscustomobject]@{Index=0; Model='TEST DRIVE'; Size=500000000000; InterfaceType='IDE'} }
            'Win32_LogicalDisk' { [pscustomobject]@{DeviceID='C:'; FileSystem='NTFS'; DriveType=3; Size=500000000000; FreeSpace=100000000000} }
        }
    }
    . ([scriptblock]::Create($source))
}
$env:DISKSEER_LEGACY = ''
$ErrorActionPreference = 'Stop'
$snapshot = $json | ConvertFrom-Json
if ($snapshot.disks.Count -ne 1 -or $snapshot.volumes.Count -ne 1 -or $snapshot.system.osVersion -ne '6.1.7601') { throw 'Legacy inventory failed' }
if ($snapshot.disks[0].healthStatus -ne '' -or $snapshot.disks[0].mediaType -ne 'Unspecified') { throw 'Unknown health/type was guessed' }
if ($snapshot.collectionNotes.Count -ne 2 -or !$snapshot.system.lastBoot) { throw 'Missing compatibility diagnostics or WMI boot date' }
Write-Output 'PASS: legacy JSON, WMI inventory, unknown data, compatibility notes and WMI timestamps'

$modernJson = & {
    function Get-Disk {
        [CmdletBinding()]
        param([Parameter(ValueFromPipeline=$true)] $InputObject)
        process {
            [pscustomobject]@{Number=3; DeviceId='PROVIDER-ONLY-91'; FriendlyName='MODERN'; BusType='NVMe'; HealthStatus='Healthy'; Size=512000000000}
            if ($null -eq $InputObject) {
                [pscustomobject]@{DeviceId='PROVIDER-ONLY-99'; FriendlyName='WITHOUT WINDOWS NUMBER'; BusType='USB'}
            }
        }
    }
    function Get-Partition { param($DriveLetter, $ErrorAction); return [pscustomobject]@{Target=3} }
    function Get-StorageReliabilityCounter {
        [CmdletBinding()]
        param([Parameter(ValueFromPipeline=$true)] $InputObject)
        process { if ($InputObject.Number -eq 3) { [pscustomobject]@{Temperature=37; Wear=0} } }
    }
    function Get-Volume {
        param($ErrorAction)
        [pscustomobject]@{DriveLetter='C'; FileSystemType='NTFS'; HealthStatus='Healthy'; OperationalStatus='OK'; Size=200000000000; SizeRemaining=50000000000}
        [pscustomobject]@{DriveLetter='H'; FileSystemType='NTFS'; HealthStatus='Unknown'; Size=1000000000}
    }
    function Get-CimInstance {
        param($ClassName, $Namespace, $ErrorAction)
        if ($ClassName -eq 'Win32_DiskDrive') {
            [pscustomobject]@{Index=3; Model='DUPLICATE WMI'; Size=512000000000}
            [pscustomobject]@{Index=7; Model='SUPPLEMENTAL WMI'; Size=1000000000; InterfaceType='USB'}
            [pscustomobject]@{Index=[uint32]::MaxValue; Model='NO WINDOWS INDEX'}
        }
    }
    function Get-WmiObject { param($Class, $Query, $Namespace, $ErrorAction) }
    . ([scriptblock]::Create($source))
}
$modern = $modernJson | ConvertFrom-Json
if ($modern.disks.Count -ne 2 -or $modern.disks[0].deviceId -cne '3' -or
    !$modern.disks[0].isSystemDisk -or $modern.disks[0].model -ne 'MODERN' -or
    $modern.disks[1].deviceId -cne '7' -or $modern.disks[1].healthStatus -ne '' -or
    $modernJson -match 'PROVIDER-ONLY|NO WINDOWS INDEX|WITHOUT WINDOWS NUMBER') { throw 'Windows disk number and WMI merge failed' }
if ($modern.collectionNotes -notcontains 'legacy-storage' -or $modern.collectionNotes -notcontains 'partial-disk-inventory') {
    throw 'Missing inventory limitations'
}
if ($modern.volumes[1].driveLetter -ne 'H' -or $modern.volumes[1].readError -ne 'unavailable' -or
    $null -ne $modern.volumes[1].freeBytes) { throw 'Unknown free space became a real zero' }
Write-Output 'PASS: Windows Number independent of provider ID, partial inventory, WMI merge and de-duplication'
