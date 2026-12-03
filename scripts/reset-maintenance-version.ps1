[CmdletBinding()]
param([Parameter(Mandatory)][string]$DataRoot, [scriptblock]$AuthorizeSelection)

$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath $DataRoot).Path
$stockPath = Join-Path $root 'stock-backend.json'
foreach ($path in @($root, $stockPath)) {
    if ((Get-Item -Force -LiteralPath $path).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unexpected link: $path" }
}
$lock = [IO.File]::Open((Join-Path $root 'version-selection.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
try {
    $stock = Get-Content -LiteralPath $stockPath -Raw | ConvertFrom-Json
    if ($stock.scopeRevision -cne 'group-evolution-company@1' -or $stock.baseCommit -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$' -or $stock.sha256 -cnotmatch '^[a-f0-9]{64}$') {
        throw 'Invalid stock maintenance backend manifest.'
    }
    $versions = Join-Path $root 'versions'
    $stockDir = Join-Path $versions $stock.baseCommit
    $stockExe = Join-Path $stockDir 'polis.exe'
    foreach ($path in @($versions, $stockDir, $stockExe)) {
        if ((Get-Item -Force -LiteralPath $path).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Unexpected link: $path" }
    }
    $source = [IO.File]::OpenRead($stockExe)
    $hasher = [Security.Cryptography.SHA256]::Create()
    try { $digest = [BitConverter]::ToString($hasher.ComputeHash($source)).Replace('-', '').ToLowerInvariant() }
    finally { $source.Dispose(); $hasher.Dispose() }
    if ($digest -cne $stock.sha256) { throw 'The registered rollback executable failed its digest check.' }
    $active = Join-Path $root 'company-active-backend.json'
    if ($AuthorizeSelection -and !(Test-Path -LiteralPath $active)) { throw 'There is no selected maintenance version for this approved case.' }
    if (Test-Path -LiteralPath $active) {
        if ((Get-Item -Force -LiteralPath $active).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw 'Unexpected active manifest link.' }
        if ($AuthorizeSelection) { & $AuthorizeSelection (Get-Content -LiteralPath $active -Raw | ConvertFrom-Json) }
        [IO.File]::Delete($active)
    }
    Write-Output "Stock backend $($stock.baseCommit) selected for the next maintenance Workbench launch."
} finally { $lock.Dispose() }
