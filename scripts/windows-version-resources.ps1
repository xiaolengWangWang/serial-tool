[CmdletBinding()]
param([switch]$Restore)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$resourcePaths = @(
    'apps/windows/rsrc_windows_amd64.syso',
    'apps/linux/rsrc_windows_amd64.syso'
)

Push-Location $repoRoot
try {
    if ($Restore) {
        foreach ($path in $resourcePaths) {
            git update-index --no-assume-unchanged -- $path
            if ($LASTEXITCODE -ne 0) { throw ('Cannot clear generated-resource index flag: ' + $path) }
            git restore --source=HEAD --worktree -- $path
            if ($LASTEXITCODE -ne 0) { throw ('Cannot restore tracked Windows resource: ' + $path) }
        }
        Write-Output 'Restored tracked Windows VERSIONINFO resources.'
        return
    }

    go install github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0
    if ($LASTEXITCODE -ne 0) { throw 'Cannot install pinned goversioninfo v1.7.0' }
    $goPath = (go env GOPATH).Trim()
    $tool = Join-Path $goPath 'bin\goversioninfo.exe'
    if (-not (Test-Path -LiteralPath $tool)) { throw ('goversioninfo executable not found: ' + $tool) }

    foreach ($path in $resourcePaths) {
        $directory = Split-Path -Parent $path
        Push-Location (Join-Path $repoRoot $directory)
        try {
            & $tool -64 -o rsrc_windows_amd64.syso versioninfo.json
            if ($LASTEXITCODE -ne 0) { throw ('VERSIONINFO generation failed: ' + $path) }
        } finally {
            Pop-Location
        }
        git update-index --assume-unchanged -- $path
        if ($LASTEXITCODE -ne 0) { throw ('Cannot mark generated resource as build-only: ' + $path) }
    }
    Write-Output 'Generated Windows VERSIONINFO resources from the current versioninfo.json files.'
} finally {
    Pop-Location
}
