[CmdletBinding()]
param(
    [string]$Image = 'polis-maintenance-go:local',
    [string]$NodeImage = 'polis-maintenance-node:local',
    [string]$GoImage,
    [string]$ToolchainArchive
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$pinned = Select-String -LiteralPath (Join-Path $repo 'go.mod') -Pattern '^toolchain go([0-9.]+)$'
if (!$pinned) { throw 'Pin the Go toolchain in go.mod before preparing the verifier.' }
$version = $pinned.Matches[0].Groups[1].Value
if (!$GoImage) { $GoImage = if ($ToolchainArchive) { 'gcc:13' } else { "golang:$version-bookworm" } }
if ($GoImage -notmatch '^[a-zA-Z0-9][a-zA-Z0-9./:@_-]*$') { throw 'Invalid Go image reference.' }
$context = (New-Item -ItemType Directory -Path (Join-Path ([IO.Path]::GetTempPath()) ('polis-maintenance-image-' + [guid]::NewGuid().ToString('N')))).FullName
try {
    Copy-Item -LiteralPath (Join-Path $repo 'go.mod'), (Join-Path $repo 'go.sum') -Destination $context
    $moduleCache = (& go env GOMODCACHE).Trim()
    if ($LASTEXITCODE -ne 0) { throw 'The Go CLI is required to prepare the module cache.' }
    $cachePrefix = (Join-Path $moduleCache 'cache/download') + [IO.Path]::DirectorySeparatorChar
    Push-Location -LiteralPath $repo
    try {
        $module = (& go mod edit -json | Out-String | ConvertFrom-Json)
        if ($LASTEXITCODE -ne 0) { throw 'Could not read go.mod.' }
        foreach ($dep in $module.Require) {
            $info = (& go mod download -json "$($dep.Path)@$($dep.Version)" | Out-String | ConvertFrom-Json)
            if ($LASTEXITCODE -ne 0) { throw "Could not resolve $($dep.Path)@$($dep.Version)." }
            foreach ($src in @($info.Info, $info.GoMod, $info.Zip)) {
                if (!$src -or !$src.StartsWith($cachePrefix, [StringComparison]::OrdinalIgnoreCase)) { throw 'Unexpected Go cache path.' }
                $dest = Join-Path (Join-Path $context 'proxy') $src.Substring($cachePrefix.Length)
                [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest))
                [IO.File]::Copy($src, $dest)
            }
        }
        # Older modules require additional go.mod files to traverse their graph.
        foreach ($line in Get-Content -LiteralPath (Join-Path $repo 'go.sum')) {
            if ($line -cnotmatch '^(\S+) (\S+)/go\.mod ') { continue }
            $relative = $Matches[1] + '/@v/' + $Matches[2] + '.mod'
            $relative = [regex]::Replace($relative, '[A-Z]', { param($m) '!' + $m.Value.ToLowerInvariant() })
            $src = Join-Path $cachePrefix $relative
            if (Test-Path -LiteralPath $src -PathType Leaf) {
                $dest = Join-Path (Join-Path $context 'proxy') $relative
                [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($dest))
                [IO.File]::Copy($src, $dest, $true)
            }
        }
    } finally { Pop-Location }
    $recipe = "FROM $GoImage" + [Environment]::NewLine
    if ($ToolchainArchive) {
        Copy-Item -LiteralPath $ToolchainArchive -Destination (Join-Path $context 'go.tar.gz')
        $recipe += "ADD go.tar.gz /usr/local/" + [Environment]::NewLine + 'ENV PATH=/usr/local/go/bin:$PATH' + [Environment]::NewLine
    }
    $recipe += @'
ENV GOTOOLCHAIN=local GOMODCACHE=/opt/polis-modules CGO_ENABLED=0
WORKDIR /opt/polis-module-lock
COPY proxy /opt/polis-proxy
COPY go.mod go.sum ./
ENV GOPROXY=file:///opt/polis-proxy GOSUMDB=off
RUN go mod download && go mod verify && chmod -R a+rX /opt/polis-modules
ENV GOPROXY=off GOSUMDB=off GOCACHE=/tmp/go-build
'@
    $recipe += [Environment]::NewLine + "RUN test `"`$(go env GOVERSION)`" = `"go$version`""
    [IO.File]::WriteAllText((Join-Path $context 'Dockerfile'), $recipe, [Text.UTF8Encoding]::new($false))
    & docker build --network none --tag $Image $context
    if ($LASTEXITCODE -ne 0) { throw 'Could not prepare the maintenance image. Check Docker Desktop Linux containers and access to the Go module proxy.' }
    & docker image inspect --format '{{.Id}}' $Image
    if ($LASTEXITCODE -ne 0) { throw 'Docker did not return the built image ID.' }
    # Linux frontend dependencies for offline trial builds. Windows node_modules lack Linux native modules.
    $nodeContext = Join-Path $context 'node'
    [void][IO.Directory]::CreateDirectory($nodeContext)
    Copy-Item -LiteralPath (Join-Path $repo 'frontend/package.json'), (Join-Path $repo 'frontend/package-lock.json') -Destination $nodeContext
    $nodeRecipe = "FROM node:24-alpine`nWORKDIR /deps`nCOPY package.json package-lock.json ./`nRUN npm ci --no-audit --no-fund --ignore-scripts && chmod -R a+rX /deps`n"
    [IO.File]::WriteAllText((Join-Path $nodeContext 'Dockerfile'), $nodeRecipe, [Text.UTF8Encoding]::new($false))
    & docker build --tag $NodeImage $nodeContext
    if ($LASTEXITCODE -ne 0) { throw 'Could not prepare the frontend dependency image. Check access to the npm registry.' }
    & docker image inspect --format '{{.Id}}' $NodeImage
    if ($LASTEXITCODE -ne 0) { throw 'Docker did not return the frontend image ID.' }
} finally {
    $tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\','/')
    if ((Split-Path $context -Parent) -eq $tempRoot -and (Split-Path $context -Leaf) -match '^polis-maintenance-image-[0-9a-f]{32}$') {
        Remove-Item -LiteralPath $context -Recurse -Force
    }
}
