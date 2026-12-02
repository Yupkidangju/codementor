$ErrorActionPreference = 'Stop'
$auditRoot = 'D:\go\codementor'
$auditQ = Join-Path $auditRoot '.task\audit16-20261202'
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$auditManifest = Get-Content -Raw (Join-Path $auditRoot 'docs\audit\evidence\audit_15\manifest.json') | ConvertFrom-Json
$auditSources = @($auditManifest.files | Where-Object { $_.path -like 'evidence/audit_15/probes/*.go' })
if ($auditSources.Count -ne 4) { throw 'Expected exactly four audit15 Go evidence sources' }
$auditArchive = Join-Path $auditRoot 'docs\audit\evidence\audit_15\probes\audit15_go_probe_sources.zip'
if (Test-Path -LiteralPath $auditArchive) { throw 'Audit evidence archive already exists; inspect before continuing' }
foreach ($entry in $auditSources) {
 $source = Join-Path (Join-Path $auditRoot 'docs\audit') $entry.path
 if ((Get-FileHash -Algorithm SHA256 -LiteralPath $source).Hash -ne $entry.sha256) { throw ('Evidence hash mismatch: '+$entry.path) }
 if (Test-Path -LiteralPath ($source+'.txt')) { throw ('Evidence target exists: '+$entry.path) }
}
$auditZip = [System.IO.Compression.ZipFile]::Open($auditArchive,[System.IO.Compression.ZipArchiveMode]::Create)
try { foreach($entry in $auditSources) { $source=Join-Path (Join-Path $auditRoot 'docs\audit') $entry.path; [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile($auditZip,$source,[IO.Path]::GetFileName($source)) | Out-Null } } finally { $auditZip.Dispose() }
$auditCorrections = @()
foreach($entry in $auditSources) {
 $source=Join-Path (Join-Path $auditRoot 'docs\audit') $entry.path
 Move-Item -LiteralPath $source -Destination ($source+'.txt')
 $auditCorrections += [pscustomobject]@{original=$entry.path;preservedAs=($entry.path+'.txt');sha256=$entry.sha256}
}
$auditCorrections | ConvertTo-Json -Depth 5 | Set-Content -Encoding UTF8 (Join-Path $auditQ 'audit-evidence-layout-correction.json')
$auditNote = @'
# Audit 15 evidence layout correction during Audit 16

The four Go replay sources in this directory were supplied by the auditor as evidence. Their mixed package declarations made the repository-wide Go ./... package discovery fail. This was an audit artifact packaging problem, not a product source defect.

During audit 16, each original source was verified against the original audit_15/manifest.json SHA-256 before being moved unchanged from *.go to *.go.txt. A ZIP copy is also provided as audit15_go_probe_sources.zip. The historical audit report and manifest remain unchanged; audit 16 evidence records the original path, preserved path, and matching hash.

For replay, copy the chosen .go.txt file to a .go file in its documented isolated package or Go overlay. Do not put mixed-package replay source files loose under the product Go module. No product source, tests, configuration, or executable was changed by this correction.
'@
[IO.File]::WriteAllText((Join-Path $auditRoot 'docs\audit\evidence\audit_15\probes\LAYOUT_NOTE_AUDIT16.md'),$auditNote,[Text.UTF8Encoding]::new($false))
Set-Location $auditRoot
$ErrorActionPreference = 'Continue'
& go vet ./... *> (Join-Path $auditQ 'go-vet.log')
$auditVetExit = $LASTEXITCODE
$env:CGO_ENABLED = '1'
$env:PATH = 'C:\msys64\mingw64\bin;' + $env:PATH
& go test -p=1 -parallel=1 -race -count=1 -json ./internal/... *> (Join-Path $auditQ 'go-tests.jsonl')
$auditRaceExit = $LASTEXITCODE
[pscustomobject]@{vet=$auditVetExit;race=$auditRaceExit;time=(Get-Date -Format o)} | ConvertTo-Json | Set-Content -Encoding UTF8 (Join-Path $auditQ 'go-status.json')
Get-Content -Raw (Join-Path $auditQ 'go-status.json')
