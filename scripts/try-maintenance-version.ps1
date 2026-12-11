[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Repository,
    [Parameter(Mandatory)][uri]$WorkbenchUrl,
    [string]$CompanyId = $env:POLIS_MAINTENANCE_TRIAL_COMPANY,
    [string]$CaseId = $env:POLIS_MAINTENANCE_TRIAL_CASE,
    [string]$SessionToken = $env:POLIS_DESKTOP_SESSION_TOKEN,
    [string]$BuilderImage = 'polis-maintenance-go:local',
    [string]$PostgresImage,
    [string]$ActivateForMaintenance,
    [string]$RevertForMaintenance,
    [switch]$CheckTrialReady,
    [switch]$AutomaticTrial,
    [switch]$SmokeOnly
)

# Run from the operator's checkout. Candidate files enter Docker only as a Git archive.
$ErrorActionPreference = 'Stop'
$stage = 'tools'
trap {
    [Console]::Error.WriteLine("POLIS_TRIAL_ERROR $stage")
    if ($AutomaticTrial -or $CheckTrialReady) { exit 1 }
    break
}
if (($CheckTrialReady -or $AutomaticTrial) -and
    (!$SmokeOnly -or $ActivateForMaintenance -or $RevertForMaintenance -or ($CheckTrialReady -and $AutomaticTrial))) {
    throw 'Automatic trials and readiness checks must run independently in smoke-only mode.'
}
# Tauri resources can use verbatim paths. Windows PowerShell 5.1 treats their prefix as an unknown drive.
$toolsPath = $PSScriptRoot
if ($toolsPath.StartsWith('\\?\')) { $toolsPath = $toolsPath.Substring(4) }
$dockerfile = Join-Path $toolsPath 'maintenance-backend.Dockerfile'
$proxyConfig = Join-Path $toolsPath 'maintenance-trial-proxy.conf'
if (!(Test-Path -LiteralPath $dockerfile -PathType Leaf) -or !(Test-Path -LiteralPath $proxyConfig -PathType Leaf)) {
    throw 'The installed maintenance tools are incomplete.'
}
$stage = 'approval'
if (!$WorkbenchUrl.IsAbsoluteUri -or !$WorkbenchUrl.IsLoopback -or
    $WorkbenchUrl.Scheme -notin @('http','https') -or $WorkbenchUrl.UserInfo -or
    $WorkbenchUrl.AbsolutePath -ne '/' -or $WorkbenchUrl.Query -or $WorkbenchUrl.Fragment) {
    throw 'WorkbenchUrl must be the origin of a local Workbench.'
}
if (!$CheckTrialReady) {
    if ([string]::IsNullOrWhiteSpace($SessionToken)) { throw 'A Workbench session token is required.' }
    if ($CompanyId -notmatch '^[a-zA-Z0-9_-]{1,80}$' -or $CaseId -notmatch '^[a-zA-Z0-9_-]{1,80}$') { throw 'Valid company and case IDs are required.' }
}
if ($CheckTrialReady -or $AutomaticTrial) {
    [Environment]::SetEnvironmentVariable('POLIS_DESKTOP_SESSION_TOKEN', $null, 'Process')
}
$stage = 'source'
$repositoryPath = (Resolve-Path -LiteralPath $Repository).Path
function Get-ApprovedEvidence {
    $caseUrl = '{0}/api/workbench/companies/{1}/maintenance/{2}' -f $WorkbenchUrl.GetLeftPart('Authority'), $CompanyId, $CaseId
    $headers = @{Authorization = "Bearer $SessionToken"}
    $companies = Invoke-RestMethod -Uri ($WorkbenchUrl.GetLeftPart('Authority') + '/api/workbench/companies') -Headers $headers -MaximumRedirection 0 -TimeoutSec 10
    $owners = @($companies | Where-Object { $_.selfEvolution -is [bool] -and $_.selfEvolution -and $_.state -ceq 'active' })
    if ($owners.Count -ne 1 -or $owners[0].id -cne $CompanyId) { throw 'The current maintenance owner is required for this version action.' }
    $case = Invoke-RestMethod -Uri $caseUrl -Headers $headers -MaximumRedirection 0 -TimeoutSec 10
    $evidence = $case.evidence
    if ($case.id -cne $CaseId -or $case.companyId -cne $CompanyId -or $case.status -cne 'approved' -or
        $evidence.passed -isnot [bool] -or !$evidence.passed -or !$evidence.testEvidence -or !$evidence.diff -or
        $evidence.baseCommit -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$' -or $evidence.candidateCommit -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$' -or
        $evidence.candidateCommit -ceq $evidence.baseCommit) {
        throw 'The selected case requires an approved, passing candidate with immutable Git evidence.'
    }
    if ($AutomaticTrial -and ($case.isEvolution -isnot [bool] -or !$case.isEvolution -or
        $case.reviewedCommit -cne $evidence.candidateCommit -or $case.trialStatus -cne 'testing' -or
        $evidence.baseCommit -cne $env:POLIS_MAINTENANCE_TRIAL_BASE_COMMIT -or
        $evidence.candidateCommit -cne $env:POLIS_MAINTENANCE_TRIAL_CANDIDATE_COMMIT)) {
        throw 'The authorized automatic trial changed.'
    }
    if ($ActivateForMaintenance -and $case.isEvolution -and
        ($case.trialStatus -cne 'promoted' -or $case.reviewedCommit -cne $evidence.candidateCommit)) {
        throw 'Automatic candidates require successful promotion before desktop selection.'
    }
    return $evidence
}
function Invoke-TrialProcess([string]$command, [string[]]$arguments, [int]$timeoutSeconds) {
    $start = [Diagnostics.ProcessStartInfo]::new()
    $start.FileName = $command
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    # ProcessStartInfo.Arguments also works in Windows PowerShell 5.1. Escape quotes and trailing backslashes per argv rules.
    $start.Arguments = ($arguments | ForEach-Object { '"' + ($_ -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1') + '"' }) -join ' '
    $start.EnvironmentVariables.Remove('POLIS_DESKTOP_SESSION_TOKEN')
    if ($command -eq 'git') {
        foreach ($name in @($start.EnvironmentVariables.Keys)) {
            if ($name -like 'GIT_*') { $start.EnvironmentVariables.Remove($name) }
        }
    } elseif ($arguments[0] -ne 'context') {
        foreach ($name in @('DOCKER_HOST','DOCKER_CONTEXT','BUILDKIT_HOST','BUILDX_BUILDER')) { $start.EnvironmentVariables.Remove($name) }
    }
    $process = [Diagnostics.Process]::Start($start)
    try {
        $output = $process.StandardOutput.ReadToEndAsync()
        $errors = $process.StandardError.ReadToEndAsync()
        if (!$process.WaitForExit($timeoutSeconds * 1000)) {
            if ($env:OS -eq 'Windows_NT') { & taskkill /T /F /PID $process.Id | Out-Null } else { $process.Kill() }
            throw "$command exceeded the $timeoutSeconds second time limit."
        }
        if ($process.ExitCode) {
            $detail = $errors.Result.Trim()
            if ($detail.Length -gt 1200) { $detail = $detail.Substring($detail.Length - 1200) }
            throw "$command failed (exit $($process.ExitCode)). $detail"
        }
        if ($output.Result.Length) { $output.Result.TrimEnd([char[]]"`r`n") -split '\r?\n' }
    } finally { $process.Dispose() }
}
function Invoke-TrialDocker {
    $timeout = if ($args[0] -eq 'build') { 300 } elseif ($args[0] -in @('run','create')) { 180 } else { 30 }
    Invoke-TrialProcess 'docker' (@('--host', $dockerEndpoint) + $args) $timeout
}
function Invoke-RepositoryGit {
    Invoke-TrialProcess 'git' (@('--no-replace-objects', '-C', $repositoryPath) + $args) 30
}
function Read-Commit([string]$revision) {
    Invoke-RepositoryGit rev-parse --verify "$revision^{commit}"
}
function Assert-RegularPath([string]$path) {
    if ((Get-Item -Force -LiteralPath $path).Attributes -band [IO.FileAttributes]::ReparsePoint) {
        throw "Version selection requires an ordinary file or directory: $path"
    }
}
function Get-BackendHash([string]$path) {
    $hasher = [Security.Cryptography.SHA256]::Create()
    $source = [IO.File]::OpenRead($path)
    try { return [BitConverter]::ToString($hasher.ComputeHash($source)).Replace('-', '').ToLowerInvariant() }
    finally { $source.Dispose(); $hasher.Dispose() }
}
function Assert-GoChanges([string]$base, [string]$tip) {
    $paths = @(Invoke-RepositoryGit diff --no-renames --name-only $base $tip)
    if (!$paths.Count -or @($paths | Where-Object { $_ -cnotmatch '^(?:(?:internal|cmd/polis)/.+\.go|db/migrations/[^/]+\.sql|frontend/(?!node_modules/|dist/).+)$' }).Count) {
        throw 'Maintenance activation supports Go backend and SQL migration changes with identical module and desktop files.'
    }
}
function Assert-SelectionBase([string]$selected) {
    if ($evidence.baseCommit -ceq $selected) { return }
    # Skipped desktop installations are safe only along this company's reviewed, promoted chain.
    $url = '{0}/api/workbench/companies/{1}/maintenance' -f $WorkbenchUrl.GetLeftPart('Authority'), $CompanyId
    $queue = Invoke-RestMethod -Uri $url -Headers @{Authorization = "Bearer $SessionToken"} -MaximumRedirection 0 -TimeoutSec 10
    $promotions = @{}
    foreach ($entry in $queue.cases) {
        if ($entry.companyId -ceq $CompanyId -and $entry.status -ceq 'approved' -and $entry.trialStatus -ceq 'promoted' -and
            $entry.isEvolution -is [bool] -and $entry.isEvolution -and $entry.evidence.passed -is [bool] -and $entry.evidence.passed -and
            $entry.reviewedCommit -ceq $entry.evidence.candidateCommit) {
            $promotions[$entry.reviewedCommit] = $entry
        }
    }
    $mismatch = 'Approved base differs from the selected maintenance backend or a promotion is missing.'
    if ($promotions[$candidate].id -cne $CaseId -or $candidate -ceq $selected) { throw $mismatch }
    $cursor = $candidate
    foreach ($line in (Invoke-RepositoryGit rev-list --first-parent --parents "$selected..$candidate")) {
        $parent = $promotions[$cursor].evidence.baseCommit
        if (!$parent -or $line -cne "$cursor $parent") { throw $mismatch }
        Assert-GoChanges $parent $cursor
        $cursor = $parent
    }
    if ($cursor -cne $selected) { throw $mismatch }
}

if ($RevertForMaintenance) {
    $stage = 'selection'
    if ($ActivateForMaintenance) { throw 'Select one maintenance version action.' }
    # The reset script calls this check while holding the same lock used by activation.
    & (Join-Path $toolsPath 'reset-maintenance-version.ps1') -DataRoot $RevertForMaintenance -AuthorizeSelection {
        param($selection)
        $approved = Get-ApprovedEvidence
        if ($selection.companyId -cne $CompanyId -or $selection.caseId -cne $CaseId -or
            $selection.baseCommit -cne $approved.baseCommit -or $selection.candidateCommit -cne $approved.candidateCommit) {
            throw 'The selected maintenance version belongs to a different approved case.'
        }
    }
    return
}
if (!$CheckTrialReady) {
    $stage = 'approval'
    $evidence = Get-ApprovedEvidence
    $candidate = $evidence.candidateCommit
    $verification = $evidence.testEvidence | ConvertFrom-Json
    if ($verification.image -cnotmatch '^sha256:[a-f0-9]{64}$' -or $verification.baseCommit -cne $evidence.baseCommit -or
        $verification.candidateCommit -cne $candidate -or $verification.passed -isnot [bool] -or !$verification.passed) {
        throw 'The approved regression evidence must match this commit pair and identify the verifier image.'
    }
    $stage = 'source'
    $parentLine = Invoke-RepositoryGit rev-list --parents -n 1 $candidate
    if ($parentLine -cne "$candidate $($evidence.baseCommit)" -or
        (Read-Commit "refs/polis/maintenance/$candidate") -cne $candidate) {
        throw 'Local maintenance ref or candidate parent differs from the approved evidence.'
    }
}
if ($ActivateForMaintenance -or $AutomaticTrial) {
    # Out-of-scope changes are permanent for this candidate; report them separately.
    $stage = 'scope'
    Assert-GoChanges $evidence.baseCommit $candidate
}
if ($ActivateForMaintenance) {
    $stage = 'selection'
    $versionRoot = (Resolve-Path -LiteralPath $ActivateForMaintenance).Path
    Assert-RegularPath $versionRoot
    $stockPath = Join-Path $versionRoot 'stock-backend.json'
    Assert-RegularPath $stockPath
    $selectionPath = Join-Path $versionRoot 'company-active-backend.json'
    if (Test-Path -LiteralPath $selectionPath) {
        Assert-RegularPath $selectionPath
        $installedBase = (Get-Content -LiteralPath $selectionPath -Raw | ConvertFrom-Json).candidateCommit
    } else {
        $installedBase = (Get-Content -LiteralPath $stockPath -Raw | ConvertFrom-Json).baseCommit
    }
    if ($installedBase -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$') { throw 'Invalid registered base commit.' }
    # Reject incompatible historical releases before building. Recheck under the selection lock below.
    Assert-SelectionBase $installedBase
}

$trial = 'polis-trial-' + [guid]::NewGuid().ToString('N')
$contextPath = Join-Path ([IO.Path]::GetTempPath()) $trial
$archivePath = Join-Path $contextPath 'source.tar'
$appName = "$trial-app"
$proxyName = "$trial-proxy"
$dbName = "$trial-db"
$network = "$trial-net"
$image = "${trial}:backend"
$builder = "${trial}:builder"
$database = 'polis_r0_trial'
$dbPassword = [guid]::NewGuid().ToString('N')
$dbAdminPassword = [guid]::NewGuid().ToString('N')
$trialToken = [guid]::NewGuid().ToString('N')
$runtimeLimits = @('--read-only','--cap-drop','ALL','--security-opt','no-new-privileges','--pids-limit','128','--memory','512m','--cpus','2',
                  '--tmpfs','/tmp:rw,nosuid,nodev,noexec,size=128m,mode=1777')
$label = "polis.maintenance.trial=$trial"
$networkCreated = $false
$builderTagged = $false
$imageBuilt = $false
$windowsBuilt = $false
$windowsImage = "${trial}:windows"
$stage = 'docker'
$dockerEndpoint = $env:DOCKER_HOST
if (!$dockerEndpoint -or $env:DOCKER_CONTEXT) {
    $dockerContext = Invoke-TrialProcess 'docker' @('context', 'inspect') 10
    $dockerEndpoint = @($dockerContext -join "`n" | ConvertFrom-Json)[0].Endpoints.docker.Host
}
if ($dockerEndpoint -cnotmatch '^npipe:////\./pipe/[\w.-]+$' -and $dockerEndpoint -cnotmatch '^unix:///(?!/).+$') {
    throw 'The candidate requires a local Docker named pipe or Unix socket.'
}
$installed = @(Invoke-TrialDocker image ls --format '{{.Repository}}:{{.Tag}}')
if (!$PostgresImage) {
    $PostgresImage = if ($installed -contains 'postgres:18' -or $installed -notcontains 'polis-maintenance-postgres:local') { 'postgres:18' } else { 'polis-maintenance-postgres:local' }
}
$stage = 'builder'
# An approval is bound to an immutable image ID. Re-tagging the default builder must not change historical builds.
$buildRef = if ($CheckTrialReady) { $BuilderImage } else { $verification.image }
$builderId = Invoke-TrialDocker image inspect --format '{{.Id}}' -- $buildRef
if (!$CheckTrialReady -and $builderId -cne $verification.image) { throw 'The approved builder image is unavailable.' }
$stage = 'database_image'
$dbImage = Invoke-TrialDocker image inspect --format '{{.Id}}' -- $PostgresImage
$stage = 'proxy_image'
$proxyImage = Invoke-TrialDocker image inspect --format '{{.Id}}' -- 'nginx:1.27-alpine'
$stage = 'frontend_image'
$nodeImage = Invoke-TrialDocker image inspect --format '{{.Id}}' -- 'polis-maintenance-node:local'
if ($CheckTrialReady) {
    Write-Output 'POLIS_TRIAL_READY'
    return
}
$cleaned = $true
try {
    $stage = 'builder'
    Invoke-TrialDocker tag $builderId $builder
    $builderTagged = $true
    $stage = 'source'
    [IO.Directory]::CreateDirectory($contextPath) | Out-Null
    Invoke-RepositoryGit archive --format=tar "--output=$archivePath" $candidate -- go.mod go.sum cmd/polis internal db
    $stage = 'build'
    Invoke-TrialDocker build --builder default --network none --pull=false --build-arg "BUILDER=$builder" --build-arg "REVISION=$candidate" --file $dockerfile --tag $image $contextPath
    $imageBuilt = $true
    # Frontend changes must build offline against the operator's installed dependencies.
    if (@(Invoke-RepositoryGit diff --no-renames --name-only $evidence.baseCommit $candidate -- frontend).Count) {
        $stage = 'build'
        $frontendDir = Join-Path $contextPath 'frontend'
        $frontendArchive = Join-Path $contextPath 'frontend.tar'
        Invoke-RepositoryGit archive --format=tar "--output=$frontendArchive" "${candidate}:frontend"
        [IO.Directory]::CreateDirectory($frontendDir) | Out-Null
        & tar -xf $frontendArchive -C $frontendDir
        if ($LASTEXITCODE) { throw 'Frontend source extraction failed.' }
        Invoke-TrialDocker run --rm --pull never --label $label --network none --memory 1536m --cpus 2 --pids-limit 256 --cap-drop ALL --security-opt no-new-privileges --volume "${frontendDir}:/src:ro" --workdir /deps --env HOME=/tmp $nodeImage sh -c 'tar -C /src --exclude=./node_modules -cf - . | tar -xf - && node node_modules/typescript/bin/tsc -b && node node_modules/vite/bin/vite.js build --outDir /tmp/polis-dist --emptyOutDir' | Out-Null
    }
    $stage = 'approval'
    $current = Get-ApprovedEvidence
    if ($current.baseCommit -cne $evidence.baseCommit -or $current.candidateCommit -cne $candidate) {
        throw 'The approved candidate changed during the build.'
    }

    $stage = 'docker'
    Invoke-TrialDocker network create --internal $network | Out-Null
    $networkCreated = $true
    $stage = 'database'
    Invoke-TrialDocker run --pull never --detach --label $label --name $dbName --network $network --network-alias trial-db --memory 768m --cpus 2 --pids-limit 160 --tmpfs '/var/lib/postgresql:rw,nosuid,nodev,size=384m' --env "POSTGRES_DB=$database" --env "POSTGRES_PASSWORD=$dbAdminPassword" $dbImage | Out-Null
    $ready = $false
    $deadline = [datetime]::UtcNow.AddSeconds(45)
    do {
        try { Invoke-TrialDocker exec $dbName pg_isready -q -h 127.0.0.1 -U postgres -d $database; $ready = $true; break } catch { }
        Start-Sleep -Milliseconds 500
    } while ([datetime]::UtcNow -lt $deadline)
    if (!$ready) { throw 'Trial PostgreSQL failed to start.' }
    Invoke-TrialDocker exec $dbName psql -X -v ON_ERROR_STOP=1 -U postgres -d $database -c "CREATE ROLE polis_runtime LOGIN PASSWORD '$dbPassword'; ALTER DATABASE $database OWNER TO polis_runtime;" | Out-Null
    $dsn = "postgres://polis_runtime:${dbPassword}@trial-db:5432/${database}?sslmode=disable"
    # The candidate sees a fresh database and its own session token. The parent Workbench token stays in this process.
    $migrationName = "$trial-migrate"
    $stage = 'migration'
    Invoke-TrialDocker run --detach --label $label --name $migrationName --network $network @runtimeLimits --env "POLIS_DSN=$dsn" $image migrate | Out-Null
    $deadline = [datetime]::UtcNow.AddMinutes(2)
    do {
        $running = Invoke-TrialDocker inspect --format '{{.State.Running}}' $migrationName
        if ($running -eq 'false') { break }
        Start-Sleep -Milliseconds 350
    } while ([datetime]::UtcNow -lt $deadline)
    if ($running -ne 'false' -or (Invoke-TrialDocker inspect --format '{{.State.ExitCode}}' $migrationName) -ne '0') {
        throw 'Candidate migration failed or timed out in the disposable database.'
    }
    $stage = 'health'
    Invoke-TrialDocker run --detach --label $label --name $appName --network $network --network-alias trial-app @runtimeLimits --env "POLIS_DSN=$dsn" --env 'POLIS_BLOB_ROOT=/tmp/polis-blobs' --env 'POLIS_WORKER_MODE=deterministic' --env 'POLIS_WORKBENCH_ADDR=0.0.0.0:8080' --env "POLIS_DESKTOP_SESSION_TOKEN=$trialToken" $image serve | Out-Null
    # Only this fixed proxy joins the published network. The candidate and database stay on the internal network.
    $stage = 'proxy'
    Invoke-TrialDocker create --pull never --label $label --name $proxyName --network bridge --publish '127.0.0.1::8080' --user 65534:65534 @runtimeLimits --volume "${proxyConfig}:/etc/nginx/conf.d/default.conf:ro" --tmpfs '/var/cache/nginx:rw,mode=1777' --tmpfs '/var/run:rw,mode=1777' --entrypoint nginx $proxyImage -g 'daemon off;' | Out-Null
    Invoke-TrialDocker network connect $network $proxyName
    Invoke-TrialDocker start $proxyName | Out-Null
    $address = Invoke-TrialDocker port $proxyName '8080/tcp'
    if ($address -notmatch '^127\.0\.0\.1:\d+$') { throw 'Trial backend requires a loopback-only endpoint.' }
    $trialUrl = "http://$address"
    $headers = @{ Authorization = "Bearer $trialToken" }
    $stage = 'health'
    $ready = $false
    for ($i = 0; $i -lt 40; $i++) {
        try {
            $health = Invoke-RestMethod -Uri "$trialUrl/healthz" -Headers $headers -MaximumRedirection 0 -TimeoutSec 2
            if ($health.service -ceq 'polis_backend' -and $health.status -ceq 'ready' -and $health.runtimeRevision -ceq $candidate) { $ready = $true; break }
        } catch { }
        Start-Sleep -Milliseconds 250
    }
    if (!$ready) { throw 'Candidate backend failed the authenticated health check.' }
    $work = Invoke-RestMethod -Uri "$trialUrl/api/desktop/active-work" -Headers $headers -MaximumRedirection 0 -TimeoutSec 5
    if ($work.active -isnot [bool] -or $work.active) { throw 'The new trial database should report no active work.' }
    if ($AutomaticTrial) {
        $stage = 'workload'
        $request = @{ Headers = $headers; MaximumRedirection = 0; TimeoutSec = 10 }
        $post = @{ Method = 'Post'; ContentType = 'application/json' }
        $companies = "$trialUrl/api/workbench/companies"
        $body = '{"id":"trial","name":"Trial","workspaceRoot":"/tmp","roster":[{"id":"emp-backend","displayName":"Backend","role":"backend","modelProfile":"test/employee"}],"requestId":"company"}'
        Invoke-RestMethod @request @post -Uri $companies -Body $body | Out-Null
        $body = '{"title":"Trial","goal":"Draft notes","requestId":"create","acceptanceContract":{"revision":"text-acceptance@1","required_text":["notes"]}}'
        $mission = Invoke-RestMethod @request @post -Uri "$companies/trial/missions" -Body $body
        if (!$mission.accepted -or $mission.targetId -notmatch '^[a-zA-Z0-9_-]{1,80}$') { throw 'Trial mission creation failed.' }
        $missionUrl = "$companies/trial/missions/$($mission.targetId)"
        Invoke-RestMethod @request @post -Uri "$missionUrl/start" -Body '{"requestId":"start","collaborative":false}' | Out-Null
        $work = Invoke-RestMethod @request -Uri "$trialUrl/api/desktop/active-work"
        if ($work.active -isnot [bool] -or !$work.active) { throw 'Trial mission did not start.' }
        Invoke-RestMethod @request @post -Uri "$missionUrl/cancel" -Body '{"requestId":"cancel"}' | Out-Null
        $work = Invoke-RestMethod @request -Uri "$trialUrl/api/desktop/active-work"
        if ($work.active -isnot [bool] -or $work.active) { throw 'Trial mission did not stop.' }
    }
    Write-Output "Candidate $candidate passed startup, migration, health and active-work checks."
    if ($ActivateForMaintenance) {
        $stage = 'build'
        Invoke-TrialDocker build --builder default --network none --pull=false --build-arg "BUILDER=$builder" --build-arg "REVISION=$candidate" --build-arg BINARY_OS=windows --file $dockerfile --tag $windowsImage $contextPath
        $windowsBuilt = $true
        $carrier = "$trial-export"
        Invoke-TrialDocker create --label $label --name $carrier --network none $windowsImage | Out-Null
        $staged = Join-Path $contextPath 'polis.exe'
        Invoke-TrialDocker cp "${carrier}:/polis" $staged
        $digest = Get-BackendHash $staged
        $stage = 'selection'
        $selectionLock = [IO.File]::Open((Join-Path $versionRoot 'version-selection.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
        try {
            $current = Get-ApprovedEvidence
            if ($current.candidateCommit -cne $candidate -or $current.baseCommit -cne $evidence.baseCommit) { throw 'Approval changed before selection.' }
            $stock = Get-Content -LiteralPath $stockPath -Raw | ConvertFrom-Json
            $stockTree = Invoke-RepositoryGit rev-parse --verify "$($stock.baseCommit)^{tree}"
            if ($stock.scopeRevision -cne 'group-evolution-company@1' -or $stock.baseCommit -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$' -or
                $stock.tree -cne $stockTree -or $stock.sha256 -cnotmatch '^[a-f0-9]{64}$') {
                throw 'The maintenance installation needs a stock manifest matching this repository.'
            }
            $versions = Join-Path $versionRoot 'versions'
            Assert-RegularPath $versions
            $stockDir = Join-Path $versions $stock.baseCommit
            Assert-RegularPath $stockDir
            $stockExe = Join-Path $stockDir 'polis.exe'
            Assert-RegularPath $stockExe
            if ((Get-BackendHash $stockExe) -cne $stock.sha256) { throw 'The registered rollback executable failed its digest check.' }
            $selected = $stock.baseCommit
            if (Test-Path -LiteralPath $selectionPath) {
                Assert-RegularPath $selectionPath
                $selection = Get-Content -LiteralPath $selectionPath -Raw | ConvertFrom-Json
                if ($selection.companyId -cne $CompanyId) { throw 'The selected maintenance version belongs to a different approved case.' }
                $selected = $selection.candidateCommit
                if ($selected -cnotmatch '^(?:[a-f0-9]{40}|[a-f0-9]{64})$') { throw 'Invalid active commit.' }
                $selectedDir = Join-Path $versions $selected
                Assert-RegularPath $selectedDir
                $selectedExe = Join-Path $selectedDir 'polis.exe'
                Assert-RegularPath $selectedExe
                if ((Get-BackendHash $selectedExe) -cne $selection.sha256) { throw 'Active backend digest mismatch.' }
            }
            Assert-SelectionBase $selected
            $versionDir = Join-Path $versions $candidate
            [IO.Directory]::CreateDirectory($versionDir) | Out-Null
            Assert-RegularPath $versionDir
            $versionExe = Join-Path $versionDir 'polis.exe'
            if (Test-Path -LiteralPath $versionExe) {
                Assert-RegularPath $versionExe
                if ((Get-BackendHash $versionExe) -cne $digest) { throw 'Version directory already contains a different executable.' }
            } else {
                $copy = Join-Path $versionDir "$trial.tmp"
                try { [IO.File]::Copy($staged, $copy); [IO.File]::Move($copy, $versionExe) }
                finally { if (Test-Path -LiteralPath $copy) { Remove-Item -LiteralPath $copy -Force } }
            }
            $manifest = [ordered]@{ companyId = $CompanyId; caseId = $CaseId; baseCommit = $evidence.baseCommit; candidateCommit = $candidate; sha256 = $digest }
            $pending = Join-Path $versionRoot "$trial.json"
            try {
                [IO.File]::WriteAllText($pending, ($manifest | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
                if (Test-Path -LiteralPath $selectionPath) { [IO.File]::Replace($pending, $selectionPath, [NullString]::Value) }
                else { [IO.File]::Move($pending, $selectionPath) }
            } finally { if (Test-Path -LiteralPath $pending) { Remove-Item -LiteralPath $pending -Force } }
            Write-Output "Selected $candidate for the next launch of maintenance Workbench at $versionRoot."
            Write-Output 'Use reset-maintenance-version.ps1 to select its stock backend again.'
        } finally { $selectionLock.Dispose() }
    } elseif (!$SmokeOnly) {
        Write-Output "Disposable Workbench API: $trialUrl"
        Write-Output "Trial-only bearer token: $trialToken"
        $null = Read-Host 'Press Enter to stop this trial and discard its database'
    }
} finally {
    if ($networkCreated) {
        try {
            $owned = @(Invoke-TrialDocker ps -aq --filter "label=$label")
            if ($owned.Count) { Invoke-TrialDocker rm --force --volumes @owned | Out-Null }
            Invoke-TrialDocker network rm $network | Out-Null
        } catch { $cleaned = $false; Write-Warning "Trial cleanup failed for $trial." }
    }
    $tags = @()
    if ($imageBuilt) { $tags += $image }
    if ($windowsBuilt) { $tags += $windowsImage }
    if ($builderTagged) { $tags += $builder }
    if ($tags.Count) {
        try { Invoke-TrialDocker image rm @tags | Out-Null } catch { $cleaned = $false; Write-Warning "Trial image cleanup failed for $trial." }
    }
    if (Test-Path -LiteralPath $archivePath) { Remove-Item -LiteralPath $archivePath -Force }
    $staged = Join-Path $contextPath 'polis.exe'
    if (Test-Path -LiteralPath $staged) { Remove-Item -LiteralPath $staged -Force }
    foreach ($leftover in @('frontend', 'frontend.tar')) {
        $path = Join-Path $contextPath $leftover
        if (Test-Path -LiteralPath $path) { Remove-Item -LiteralPath $path -Recurse -Force }
    }
    if (Test-Path -LiteralPath $contextPath) { Remove-Item -LiteralPath $contextPath }
}
if ($AutomaticTrial) {
    $stage = 'cleanup'
    if (!$cleaned) { throw 'Automatic trial cleanup failed.' }
    $stage = 'approval'
    Get-ApprovedEvidence | Out-Null
    Write-Output "POLIS_TRIAL_PASSED $CompanyId $CaseId $($evidence.baseCommit) $candidate"
}
