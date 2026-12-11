[CmdletBinding()]
param(
    [switch] $PrepareOnly,
    [string] $BuiltFromCommit,
    [switch] $RecordStockBuild,
    [string] $DataRoot = (Join-Path $env:LOCALAPPDATA 'PolisMaintenance'),
    [string] $Repository
)

$ErrorActionPreference = 'Stop'
$product = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).ProviderPath
$DataRoot = [IO.Path]::GetFullPath($DataRoot)
foreach ($setting in @('GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_COMMON_DIR', 'GIT_NAMESPACE', 'GIT_OBJECT_DIRECTORY', 'GIT_ALTERNATE_OBJECT_DIRECTORIES')) {
    if ([Environment]::GetEnvironmentVariable($setting, 'Process')) { throw "Start the maintenance Workbench outside a Git operation that sets $setting." }
}

function Invoke-Git {
    param([string[]] $Arguments)
    $output = & git @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Git failed ($LASTEXITCODE) while running $($Arguments[0])." }
    return $output
}

function Test-ProductFile([string] $path) {
    # go:embed in internal/webui needs the dist directory to exist; keep only its placeholder.
    if ($path -ceq 'internal/webui/dist/.gitkeep') { return $true }
    if ($path -match '(^|/)(\.|node_modules/|target/|dist/)' -or $path -match '[\\:\r\n]') { return $false }
    return (
        $path -match '^(go\.mod|go\.sum|README\.md|AGENTS\.md|sqlc\.yaml)$' -or
        $path -match '^(internal|cmd)/.+\.go$' -or
        $path -match '^internal/codex/testdata/r03a_t[12]_disconnect_protocol\.jsonl$' -or
        $path -match '^db/(.+\.go|(migrations|queries)/.+\.sql)$' -or
        $path -match '^frontend/src/.+\.(ts|tsx|css|svg|png)$' -or
        $path -match '^frontend/(index\.html|eslint\.config\.js|vite\.config\.ts|tsconfig(\.[a-z]+)?\.json|package(-lock)?\.json|pnpm-(lock|workspace)\.yaml)$' -or
        $path -match '^desktop/src-tauri/(src/.+\.rs|build\.rs|Cargo\.(toml|lock)|tauri\.conf\.json|capabilities/default\.json|icons/icon\.(png|ico))$' -or
        $path -match '^scripts/(go\.sh|test\.sh|prepare-maintenance-image\.ps1|start-maintenance-workbench\.(ps1|cmd)|try-maintenance-version\.ps1|reset-maintenance-version\.ps1|maintenance-backend\.Dockerfile|maintenance-trial-proxy\.conf)$'
    )
}

function Assert-PlainPath([string] $path) {
    for ($part = $path; $part; $part = [IO.Path]::GetDirectoryName($part)) {
        if (([IO.File]::Exists($part) -or [IO.Directory]::Exists($part)) -and
            (([IO.File]::GetAttributes($part) -band [IO.FileAttributes]::ReparsePoint) -ne 0)) {
            throw "Source snapshots require ordinary files and directories: $part"
        }
    }
}

function Update-SourceSnapshot([string] $destination) {
    Assert-PlainPath $destination
    $gitDir = Join-Path $destination '.git'
    Assert-PlainPath $gitDir
    if (!(Test-Path -LiteralPath $gitDir)) {
        if ((Test-Path -LiteralPath $destination) -and (Get-ChildItem -Force -LiteralPath $destination | Select-Object -First 1)) {
            throw "Snapshot destination already contains files: $destination"
        }
        Invoke-Git @('init', '--quiet', '--initial-branch=source', $destination) | Out-Null
        Invoke-Git @('-C', $destination, 'config', 'polis.sourceRoot', $product) | Out-Null
    }
    $origin = Invoke-Git @('-C', $destination, 'config', 'polis.sourceRoot')
    if ($origin -ne $product) { throw "This snapshot belongs to $origin. Select a different -DataRoot." }
    if ((Invoke-Git @('-C', $destination, 'symbolic-ref', 'HEAD')) -ne 'refs/heads/source') {
        throw "The source snapshot is on a different branch. Select a different -DataRoot."
    }
    if ((Invoke-Git @('-C', $destination, 'status', '--porcelain=v1'))) {
        throw "The baseline repository has local changes. Preserve them and select a different -DataRoot."
    }

    $originalEncoding = [Console]::OutputEncoding
    try {
        [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
        $entries = (Invoke-Git @('-C', $product, 'ls-files', '-z', '--cached', '--others', '--exclude-standard', '--',
            'go.mod', 'go.sum', 'README.md', 'AGENTS.md', 'sqlc.yaml', 'cmd', 'internal', 'db', 'frontend', 'desktop', 'scripts')) -join "`n"
    } finally { [Console]::OutputEncoding = $originalEncoding }
    $paths = [Collections.Generic.List[string]]::new()
    foreach ($name in $entries.Split([char]0)) {
        if (!(Test-ProductFile $name)) { continue }
        $absolute = Join-Path $product $name
        Assert-PlainPath $absolute
        if ([IO.File]::Exists($absolute)) { $paths.Add($name) }
    }
    if (!$paths.Contains('go.mod') -or !$paths.Contains('cmd/polis/main.go')) {
        throw 'The source checkout must contain go.mod and cmd/polis/main.go.'
    }

    $pathList = Join-Path $DataRoot ('files-' + [guid]::NewGuid().ToString('N'))
    $index = Join-Path $DataRoot ('index-' + [guid]::NewGuid().ToString('N'))
    $oldIndex = [Environment]::GetEnvironmentVariable('GIT_INDEX_FILE', 'Process')
    try {
        [IO.File]::WriteAllBytes($pathList, [Text.Encoding]::UTF8.GetBytes(($paths -join [char]0) + [char]0))
        $env:GIT_INDEX_FILE = $index
        $sourceGit = @("--git-dir=$gitDir", "--work-tree=$product", '--literal-pathspecs', '-c', 'core.autocrlf=false', '-c', 'core.safecrlf=false')
        Invoke-Git ($sourceGit + @('read-tree', '--empty')) | Out-Null
        Invoke-Git ($sourceGit + @('add', '--force', "--pathspec-from-file=$pathList", '--pathspec-file-nul')) | Out-Null
        $tree = Invoke-Git ($sourceGit + @('write-tree'))
    } finally {
        if ($null -eq $oldIndex) { Remove-Item Env:GIT_INDEX_FILE -ErrorAction SilentlyContinue }
        else { [Environment]::SetEnvironmentVariable('GIT_INDEX_FILE', $oldIndex, 'Process') }
        [IO.File]::Delete($index)
        [IO.File]::Delete($pathList)
    }

    $previous = & git -C $destination rev-parse --verify --quiet HEAD
    $parents = @()
    if ($LASTEXITCODE -eq 0) {
        if ((Invoke-Git @('-C', $destination, 'rev-parse', 'HEAD^{tree}')) -eq $tree) { return $previous }
        $parents = @('-p', $previous)
    }
    $commit = Invoke-Git (@('-C', $destination, '-c', 'user.name=Polis Workbench',
        '-c', 'user.email=maintenance@localhost', '-c', 'commit.gpgSign=false',
        'commit-tree', $tree, '-m', 'Capture local Polis product sources') + $parents)
    # Only this script's clean, separate checkout is advanced. Earlier baselines remain ancestors.
    if ($previous) {
        Invoke-Git @('-C', $destination, 'read-tree', '-u', '-m', $previous, $commit) | Out-Null
    } else {
        Invoke-Git @('-C', $destination, 'read-tree', '-u', '--reset', $commit) | Out-Null
    }
    $expected = if ($previous) { $previous } else { '0' * $commit.Length }
    Invoke-Git @('-C', $destination, 'update-ref', 'refs/heads/source', $commit, $expected) | Out-Null
    return $commit
}

function Get-BackendHash([string] $path) {
    $sha = [Security.Cryptography.SHA256]::Create()
    $file = [IO.File]::OpenRead($path)
    try { return ([BitConverter]::ToString($sha.ComputeHash($file))).Replace('-', '').ToLowerInvariant() }
    finally { $file.Dispose(); $sha.Dispose() }
}

function Save-StockBinary([string] $commit, [string] $digest, [string] $build) {
    if ($commit -cnotmatch '^(?:[0-9a-f]{40}|[0-9a-f]{64})$' -or $digest -cnotmatch '^[0-9a-f]{64}$') {
        throw 'Invalid stock backend identity.'
    }
    $directory = Join-Path $DataRoot ("versions\" + $commit)
    $binary = Join-Path $directory 'polis.exe'
    Assert-PlainPath $binary
    if (![IO.File]::Exists($binary)) {
        # Older registrations kept only the digest. Adopt their build when its bytes still match.
        Assert-PlainPath $build
        [IO.Directory]::CreateDirectory($directory) | Out-Null
        $staged = Join-Path $directory ([guid]::NewGuid().ToString('N') + '.tmp')
        try {
            [IO.File]::Copy($build, $staged)
            if ((Get-BackendHash $staged) -cne $digest) { throw 'The stock build differs from its recorded digest.' }
            [IO.File]::Move($staged, $binary)
        } finally { [IO.File]::Delete($staged) }
    }
    Confirm-Backend $binary $commit $digest
    return $binary
}

function Write-StockManifest([string] $manifest, [string] $commit, [string] $digest) {
    $contents = [ordered]@{
        scopeRevision = 'group-evolution-company@1'
        baseCommit = $commit
        tree = Invoke-Git @('-C', $Repository, 'rev-parse', ($commit + '^{tree}'))
        sha256 = $digest
    } | ConvertTo-Json
    $temp = $manifest + '.' + [Guid]::NewGuid().ToString('N')
    try {
        [IO.File]::WriteAllText($temp, $contents, [Text.UTF8Encoding]::new($false))
        if ([IO.File]::Exists($manifest)) { [IO.File]::Replace($temp, $manifest, [System.Management.Automation.Language.NullString]::Value) }
        else { [IO.File]::Move($temp, $manifest) }
    } finally { [IO.File]::Delete($temp) }
}

function Confirm-Backend([string] $file, [string] $commit, [string] $hash) {
    if ($commit -cnotmatch '^(?:[0-9a-f]{40}|[0-9a-f]{64})$' -or $hash -cnotmatch '^[0-9a-f]{64}$') {
        throw 'Invalid backend version manifest.'
    }
    Assert-PlainPath $file
    if ((Invoke-Git @('-C', $Repository, 'rev-parse', '--verify', ($commit + '^{commit}'))) -ne $commit) {
        throw 'The selected backend source commit is unavailable in the configured repository.'
    }
    if ((Get-BackendHash $file) -ne $hash) {
        throw "The selected backend has changed since it was verified: $file"
    }
}

$comparison = [StringComparison]::OrdinalIgnoreCase
if ($DataRoot.Equals($product, $comparison) -or $DataRoot.StartsWith($product + [IO.Path]::DirectorySeparatorChar, $comparison)) {
    throw 'Choose a -DataRoot outside the Polis source checkout.'
}
Assert-PlainPath $DataRoot
[IO.Directory]::CreateDirectory($DataRoot) | Out-Null
if ($Repository) {
    $Repository = (Resolve-Path -LiteralPath $Repository).ProviderPath
    $baseline = Invoke-Git @('-C', $Repository, 'rev-parse', '--verify', 'HEAD^{commit}')
} else {
    $Repository = Join-Path $DataRoot 'repository'
    $lock = [IO.File]::Open((Join-Path $DataRoot 'source.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
    try { $baseline = Update-SourceSnapshot $Repository } finally { $lock.Dispose() }
}

$settings = @{
    POLIS_MAINTENANCE_REPOSITORY = $Repository
    POLIS_MAINTENANCE_STATE_ROOT = (Join-Path $DataRoot 'worktrees')
    POLIS_DESKTOP_DATA_ROOT = (Join-Path $env:LOCALAPPDATA 'Polis')
    POLIS_DESKTOP_POLIS_EXE = (Join-Path $product 'desktop\src-tauri\target\release\polis.exe')
    POLIS_DESKTOP_POSTGRES_ROOT = (Join-Path $product '.tools\pg-windows-runtime')
    POLIS_MAINTENANCE_OPERATOR_SCRIPTS = $PSScriptRoot
    POLIS_MAINTENANCE_TRIAL_ROOT = $DataRoot
}
if (!$env:POLIS_PROVIDER_TOOL_CALL_LIMIT) { $settings.POLIS_PROVIDER_TOOL_CALL_LIMIT = '48' }
$desktop = Join-Path $product 'desktop\src-tauri\target\release\polis-desktop.exe'
if ($env:CARGO_TARGET_DIR) {
    # tauri build honours CARGO_TARGET_DIR, so the freshest shell lands there.
    $cargoDesktop = Join-Path $env:CARGO_TARGET_DIR 'release\polis-desktop.exe'
    if ([IO.File]::Exists($cargoDesktop)) { $desktop = $cargoDesktop }
}
$stockManifest = Join-Path $DataRoot 'stock-backend.json'
$activeManifest = Join-Path $DataRoot 'company-active-backend.json'
Assert-PlainPath $stockManifest
Assert-PlainPath $activeManifest
$stock = $null
if ($RecordStockBuild -or (!$PrepareOnly -and [IO.File]::Exists($stockManifest))) {
    $lock = [IO.File]::Open((Join-Path $DataRoot 'version-selection.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
    try {
        if ([IO.File]::Exists($stockManifest)) { $stock = [IO.File]::ReadAllText($stockManifest) | ConvertFrom-Json }
        if ($RecordStockBuild) {
            if ($Repository -ne (Join-Path $DataRoot 'repository') -or !$BuiltFromCommit -or $BuiltFromCommit -cne $baseline) {
                throw 'Build from the reported snapshot, then supply the same SHA using -RecordStockBuild -BuiltFromCommit.'
            }
            $hash = Get-BackendHash $settings.POLIS_DESKTOP_POLIS_EXE
            if ([IO.File]::Exists($activeManifest) -and ($stock.baseCommit -cne $baseline -or $stock.sha256 -cne $hash)) {
                throw 'Restore the stock backend before registering a new rollback target.'
            }
            $settings.POLIS_DESKTOP_POLIS_EXE = Save-StockBinary $baseline $hash $settings.POLIS_DESKTOP_POLIS_EXE
            if ($stock -and $stock.scopeRevision -cne 'group-evolution-company@1') {
                $legacy = Join-Path $DataRoot ('legacy-stock-' + (Get-BackendHash $stockManifest) + '.json')
                Assert-PlainPath $legacy
                if (![IO.File]::Exists($legacy)) { [IO.File]::Copy($stockManifest, $legacy) }
            }
            Write-StockManifest $stockManifest $baseline $hash
            $stock = [IO.File]::ReadAllText($stockManifest) | ConvertFrom-Json
        } elseif ($stock) {
            if ($stock.scopeRevision -cne 'group-evolution-company@1') {
                throw 'This registration is from an earlier company policy. Register the matching newly built stock backend with -RecordStockBuild before launching its trial environment.'
            }
            $settings.POLIS_DESKTOP_POLIS_EXE = Save-StockBinary $stock.baseCommit $stock.sha256 $settings.POLIS_DESKTOP_POLIS_EXE
        }
    } finally { $lock.Dispose() }
}
Write-Host "Repair source: $Repository"
Write-Host "Baseline: $baseline"
Write-Host "Workbench data: $($settings.POLIS_DESKTOP_DATA_ROOT)"
if ($PrepareOnly) { return }
if (!$stock) { throw 'Register the stock backend for the dedicated evolution company with -RecordStockBuild before launching its trial environment.' }
if ([IO.File]::Exists($activeManifest)) {
    $active = [IO.File]::ReadAllText($activeManifest) | ConvertFrom-Json
    if ($active.companyId -cnotmatch '^[A-Za-z0-9_-]{1,80}$' -or $active.caseId -cnotmatch '^[A-Za-z0-9_-]{1,80}$' -or
        $active.baseCommit -cnotmatch '^(?:[0-9a-f]{40}|[0-9a-f]{64})$' -or $active.candidateCommit -cnotmatch '^(?:[0-9a-f]{40}|[0-9a-f]{64})$') {
        throw 'The selected trial backend requires a company, approved case and full Git commits.'
    }
    $parents = Invoke-Git @('-C', $Repository, 'rev-list', '--parents', '-n', '1', $active.candidateCommit)
    if ($parents -cne "$($active.candidateCommit) $($active.baseCommit)") { throw 'The selected backend has a different source parent.' }
    Invoke-Git @('-C', $Repository, 'merge-base', '--is-ancestor', $stock.baseCommit, $active.baseCommit) | Out-Null
    $selected = Join-Path $DataRoot ("versions\" + $active.candidateCommit + "\polis.exe")
    Confirm-Backend $selected $active.candidateCommit $active.sha256
    $settings.POLIS_DESKTOP_POLIS_EXE = $selected
    $settings.POLIS_MAINTENANCE_BASE_COMMIT = $active.candidateCommit
    $settings.POLIS_DESKTOP_EXPECTED_BACKEND_COMMIT = $active.candidateCommit
} elseif ($stock) {
    $settings.POLIS_MAINTENANCE_BASE_COMMIT = $stock.baseCommit
    $settings.POLIS_DESKTOP_EXPECTED_BACKEND_COMMIT = $stock.baseCommit
}
Write-Host "Selected backend baseline: $($settings.POLIS_MAINTENANCE_BASE_COMMIT)"
foreach ($required in @($desktop, $settings.POLIS_DESKTOP_POLIS_EXE, (Join-Path $settings.POLIS_DESKTOP_POSTGRES_ROOT 'bin\postgres.exe'))) {
    if (!(Test-Path -LiteralPath $required -PathType Leaf)) { throw "Missing desktop runtime file: $required" }
}
# Executables launched from inside the source checkout may be denied writes by the
# workspace host, so run the desktop host and PostgreSQL from copies under DataRoot.
$runBin = Join-Path $DataRoot 'desktop-bin'
Assert-PlainPath $runBin
[IO.Directory]::CreateDirectory($runBin) | Out-Null
$runDesktop = Join-Path $runBin 'polis-desktop.exe'
Copy-Item -LiteralPath $desktop -Destination $runDesktop -Force
$runPostgres = Join-Path $DataRoot 'pg-runtime'
Assert-PlainPath $runPostgres
& robocopy $settings.POLIS_DESKTOP_POSTGRES_ROOT $runPostgres /MIR /NFL /NDL /NJH /NJS /NP | Out-Null
if ($LASTEXITCODE -ge 8) { throw "Failed to stage the PostgreSQL runtime ($LASTEXITCODE)." }
$settings.POLIS_DESKTOP_POSTGRES_ROOT = $runPostgres
$start = [Diagnostics.ProcessStartInfo]::new()
$start.FileName = $runDesktop
$start.WorkingDirectory = $runBin
$start.UseShellExecute = $false
foreach ($key in $settings.Keys) { $start.EnvironmentVariables[$key] = $settings[$key] }
[Diagnostics.Process]::Start($start).Dispose()
