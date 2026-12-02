$ErrorActionPreference='Stop'
$auditRoot='D:\go\codementor'
$auditQ=Join-Path $auditRoot '.task\audit16-20261202'
$auditCandidate=Join-Path $auditQ 'candidate'
if(Test-Path -LiteralPath $auditCandidate){throw 'Audit candidate already exists; inspect first'}
$auditPack=Get-Content -Raw -Encoding UTF8 (Join-Path $auditQ 'probe_pack.json') | ConvertFrom-Json
foreach($entry in $auditPack.delta.files){$p=Join-Path $auditRoot $entry.path;if((Get-FileHash -Algorithm SHA256 -LiteralPath $p).Hash -ne $entry.sha256){throw ('Current input changed: '+$entry.path)}}
New-Item -ItemType Directory -Path $auditCandidate | Out-Null
$auditFiles=@(& git -C $auditRoot -c core.safecrlf=false ls-files)
$auditFiles+=@('frontend/scripts/test-async-state.mjs','frontend/src/lib/asyncGuard.ts','frontend/src/lib/composerKeyGuard.ts')
foreach($relative in ($auditFiles | Sort-Object -Unique)){
 if($relative -match '^(docs/|frontend/node_modules/|frontend/dist/)'){continue}
 $from=Join-Path $auditRoot $relative
 if(-not (Test-Path -LiteralPath $from -PathType Leaf)){continue}
 $to=Join-Path $auditCandidate $relative
 [IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($to)) | Out-Null
 [IO.File]::Copy($from,$to,$false)
}
Copy-Item -LiteralPath (Join-Path $auditRoot 'frontend\dist') -Destination (Join-Path $auditCandidate 'frontend\dist') -Recurse
$auditVerified=@()
foreach($entry in $auditPack.delta.files){$p=Join-Path $auditCandidate $entry.path;if(Test-Path -LiteralPath $p){$h=(Get-FileHash -Algorithm SHA256 -LiteralPath $p).Hash;if($h -ne $entry.sha256){throw ('Candidate hash mismatch: '+$entry.path)};$auditVerified += [pscustomobject]@{path=$entry.path;sha256=$h}}}
$auditVerified | ConvertTo-Json -Depth 5 | Set-Content -Encoding UTF8 (Join-Path $auditQ 'candidate-delta-verification.json')
foreach($entry in $auditPack.files){$p=Join-Path $auditCandidate $entry.path;[IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($p)) | Out-Null;[IO.File]::WriteAllText($p,$entry.content,[Text.UTF8Encoding]::new($false));if((Get-FileHash -Algorithm SHA256 -LiteralPath $p).Hash -ne $entry.sha256){throw ('Probe hash mismatch: '+$entry.path)}}
Set-Location $auditCandidate
$ErrorActionPreference='Continue'
$env:CGO_ENABLED='0'
& go test -p=1 -parallel=1 -count=1 -run 'TestAudit(15ExistingSkillEditPreservesResources|15MathAccentPreservation|16SkillResourceMutationContract|16CDPFetchBurst)$' -v ./internal/skills ./internal/export ./internal/browser *> (Join-Path $auditQ 'targeted-probes.log')
$auditTargetExit=$LASTEXITCODE
& go run ./auditprobes/workspace *> (Join-Path $auditQ 'workspace-probes.json')
$auditWorkspaceExit=$LASTEXITCODE
& go run ./auditprobes/basename *> (Join-Path $auditQ 'basename-probes.json')
$auditBasenameExit=$LASTEXITCODE
[pscustomobject]@{targeted=$auditTargetExit;workspace=$auditWorkspaceExit;basename=$auditBasenameExit;time=(Get-Date -Format o)} | ConvertTo-Json | Set-Content -Encoding UTF8 (Join-Path $auditQ 'targeted-status.json')
Get-Content -Raw (Join-Path $auditQ 'targeted-status.json')
