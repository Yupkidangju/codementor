<#
.SYNOPSIS
    Builds CodeMentor for Windows using Wails v3, with pre-flight tool checks,
    version metadata validation, frontend typechecking, Go vet/tests, and output inspection.

.EXAMPLE
    .\build.ps1
    .\build.ps1 -Clean -SkipTests
    .\build.ps1 -Arch arm64 -SkipTests
    .\build.ps1 -Race
    .\build.ps1 -Run
#>
[CmdletBinding()]
param(
    [ValidateSet('amd64', 'arm64')]
    [string]$Arch = 'amd64',

    [switch]$Dev,
    [switch]$SkipTests,
    [switch]$Race,
    [switch]$Clean,
    [switch]$Run
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Continue'

$ProjectRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
if (-not $ProjectRoot) {
    $ProjectRoot = (Get-Location).Path
}

function Invoke-Step {
    param(
        [Parameter(Mandatory = $true)][string]$Label,
        [Parameter(Mandatory = $true)][scriptblock]$Action
    )
    Write-Host "`n==> $Label" -ForegroundColor Cyan
    $global:LASTEXITCODE = 0
    & $Action
    if ($LASTEXITCODE -ne 0) {
        throw "$Label failed with exit code $LASTEXITCODE."
    }
}

function Require-Tool {
    param(
        [Parameter(Mandatory = $true)][string]$Name,
        [string]$Hint = ''
    )
    $cmd = Get-Command $Name -ErrorAction SilentlyContinue
    if (-not $cmd) {
        $msg = "Required tool '$Name' was not found on PATH."
        if ($Hint) {
            $msg += " $Hint"
        }
        throw $msg
    }
    return $cmd
}

$stopwatch = [System.Diagnostics.Stopwatch]::StartNew()
Push-Location $ProjectRoot
try {
    Write-Host "=== CodeMentor Windows Build ===" -ForegroundColor Green
    Write-Host "Root: $ProjectRoot | Arch: $Arch | Dev: $($Dev.IsPresent) | SkipTests: $($SkipTests.IsPresent) | Race: $($Race.IsPresent) | Clean: $($Clean.IsPresent)"

    # 1. Pre-flight toolchain checks
    $null = Require-Tool -Name 'go' -Hint 'Install Go 1.26+.'
    $null = Require-Tool -Name 'node' -Hint 'Install Node.js ^22.22.2 || ^24.15.0 || >=26.0.0 (Node 24.15.0+ recommended).'
    $null = Require-Tool -Name 'npm' -Hint 'Install npm (bundled with Node.js).'
    $null = Require-Tool -Name 'wails3' -Hint 'Install with: go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 and add %USERPROFILE%\go\bin to PATH.'

    if ($Race -and -not $SkipTests) {
        $null = Require-Tool -Name 'gcc' -Hint '-Race requires CGO with gcc installed on PATH (e.g. MSYS2/MinGW-w64).'
    }

    $wailsVer = ((wails3 version 2>&1 | Select-Object -First 1) -as [string])
    if ($wailsVer) { $wailsVer = $wailsVer.Trim() }
    $global:LASTEXITCODE = 0
    Write-Host ("Tools: " + (go version).Trim() + " | node " + (node -v).Trim() + " | wails3 " + $wailsVer)

    # 2. Check version metadata consistency
    $infoPath = Join-Path $ProjectRoot 'build\windows\info.json'
    $pkgPath = Join-Path $ProjectRoot 'frontend\package.json'
    $expectedVersion = ''
    if ((Test-Path $infoPath) -and (Test-Path $pkgPath)) {
        $infoJson = Get-Content -Raw -Encoding UTF8 $infoPath | ConvertFrom-Json
        $pkgJson = Get-Content -Raw -Encoding UTF8 $pkgPath | ConvertFrom-Json
        $infoVer = [string]$infoJson.fixed.product_version
        $fileVer = [string]$infoJson.fixed.file_version
        $pkgVer = [string]$pkgJson.version
        $expectedVersion = $infoVer
        if ($infoVer -ne $fileVer -or $infoVer -ne $pkgVer) {
            Write-Warning "Version mismatch detected: info.json(product=$infoVer, file=$fileVer), frontend/package.json($pkgVer)"
        } else {
            Write-Host "Version metadata: $expectedVersion"
        }
    }

    # 3. Optional scoped cleanup of generated build outputs only
    if ($Clean) {
        Write-Host "`n==> Cleaning generated build artifacts" -ForegroundColor Cyan
        $exeToRemove = Join-Path $ProjectRoot 'bin\CodeMentor.exe'
        $distToRemove = Join-Path $ProjectRoot 'frontend\dist'
        if (Test-Path $exeToRemove) {
            Remove-Item -Force $exeToRemove
            Write-Host "Removed $exeToRemove"
        }
        if (Test-Path $distToRemove) {
            Remove-Item -Recurse -Force $distToRemove
            Write-Host "Removed $distToRemove"
        }
        Get-ChildItem -Path $ProjectRoot -Filter 'wails_windows_*.syso' -File -ErrorAction SilentlyContinue | ForEach-Object {
            Remove-Item -Force $_.FullName
            Write-Host "Removed $($_.FullName)"
        }
    }

    # 4. Ensure frontend dependencies exist
    $frontendDir = Join-Path $ProjectRoot 'frontend'
    if (-not (Test-Path (Join-Path $frontendDir 'node_modules'))) {
        Push-Location $frontendDir
        try {
            Invoke-Step -Label 'Installing frontend dependencies (npm install)' -Action { npm install }
        } finally {
            Pop-Location
        }
    }

    # 5. Quality & test gates (npm run build ensures frontend/dist exists for go:embed on fresh checkouts)
    if (-not $SkipTests) {
        Push-Location $frontendDir
        try {
            Invoke-Step -Label 'Typechecking frontend (npm run check)' -Action { npm run check }
            Invoke-Step -Label 'Testing frontend markdown & sanitizer (npm test)' -Action { npm test }
            Invoke-Step -Label 'Building frontend bundle (npm run build)' -Action { npm run build }
        } finally {
            Pop-Location
        }

        Invoke-Step -Label 'Running Go static checks (go vet ./...)' -Action { go vet ./... }

        $prevCGO = $env:CGO_ENABLED
        try {
            if ($Race) {
                $env:CGO_ENABLED = '1'
                Invoke-Step -Label 'Running Go unit/integration tests (-race)' -Action { go test -race -count=1 ./internal/... }
            } else {
                Invoke-Step -Label 'Running Go unit/integration tests' -Action { go test -count=1 ./internal/... }
            }
        } finally {
            if ($null -eq $prevCGO) {
                Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
            } else {
                $env:CGO_ENABLED = $prevCGO
            }
        }
    }

    # 6. Build executable via Wails v3
    if ($Arch -eq 'amd64' -and -not $Dev) {
        Invoke-Step -Label 'Building production binary (wails3 build)' -Action { wails3 build }
    } else {
        $devFlag = if ($Dev) { 'true' } else { 'false' }
        Invoke-Step -Label "Building Windows target (ARCH=$Arch, DEV=$devFlag)" -Action {
            wails3 task windows:build "ARCH=$Arch" "DEV=$devFlag"
        }
    }

    # 7. Verify output binary metadata
    $exePath = Join-Path $ProjectRoot 'bin\CodeMentor.exe'
    if (-not (Test-Path $exePath)) {
        throw "Build succeeded but expected output was not found: $exePath"
    }
    $exeItem = Get-Item $exePath
    $exeHash = (Get-FileHash -Algorithm SHA256 $exePath).Hash.ToUpperInvariant()
    $sizeMiB = [Math]::Round($exeItem.Length / 1MB, 2)
    $verInfo = $exeItem.VersionInfo

    Write-Host "`n=== Build Complete ===" -ForegroundColor Green
    Write-Host ("Binary        : {0}" -f $exeItem.FullName)
    Write-Host ("Size          : {0:N0} bytes ({1} MiB)" -f $exeItem.Length, $sizeMiB)
    Write-Host ("SHA-256       : {0}" -f $exeHash)
    Write-Host ("ProductName   : {0}" -f $verInfo.ProductName)
    Write-Host ("ProductVersion: {0}" -f $verInfo.ProductVersion)
    Write-Host ("FileVersion   : {0}" -f $verInfo.FileVersion)
    Write-Host ("Elapsed       : {0:N2}s" -f $stopwatch.Elapsed.TotalSeconds)

    if ($expectedVersion -and $verInfo.ProductVersion -ne $expectedVersion) {
        Write-Warning "Built EXE ProductVersion ($($verInfo.ProductVersion)) does not match info.json ($expectedVersion)."
    }

    if ($Run) {
        Write-Host "`n==> Launching $exePath" -ForegroundColor Cyan
        Start-Process -FilePath $exePath -WorkingDirectory $ProjectRoot
    }
}
catch {
    Write-Host "`n[ERROR] $($_.Exception.Message)" -ForegroundColor Red
    exit 1
}
finally {
    Pop-Location
}
