$ErrorActionPreference='Stop'
$auditRoot='D:\go\codementor'
$auditQ=Join-Path $auditRoot '.task\audit16-20261202'
$auditCandidate=Join-Path $auditQ 'candidate'
$auditDeadline=(Get-Date).AddMinutes(25)
while((-not (Test-Path (Join-Path $auditQ 'frontend-status.json'))) -or (-not (Test-Path (Join-Path $auditQ 'targeted-status.json')))){
 if((Get-Date) -gt $auditDeadline){[pscustomobject]@{status='prerequisite_timeout';time=(Get-Date -Format o)} | ConvertTo-Json | Set-Content -Encoding UTF8 (Join-Path $auditQ 'native-build-status.json'); exit 2}
 Start-Sleep -Seconds 3
}
$auditFrontend=Get-Content -Raw (Join-Path $auditQ 'frontend-status.json') | ConvertFrom-Json
if($auditFrontend.build -ne 0){[pscustomobject]@{status='frontend_failed';time=(Get-Date -Format o)}|ConvertTo-Json|Set-Content -Encoding UTF8 (Join-Path $auditQ 'native-build-status.json');exit 3}
$auditDist=Join-Path $auditCandidate 'frontend\dist'
if($auditDist -ne 'D:\go\codementor\.task\audit16-20261202\candidate\frontend\dist'){throw 'Unexpected isolated dist path'}
if(Test-Path -LiteralPath $auditDist){Remove-Item -LiteralPath $auditDist -Recurse -Force}
Copy-Item -LiteralPath (Join-Path $auditQ 'dist') -Destination $auditDist -Recurse
Set-Location (Join-Path $auditCandidate 'build')
$ErrorActionPreference='Continue'
& wails3 generate syso -arch amd64 -icon windows/icon.ico -manifest windows/wails.exe.manifest -info windows/info.json -out ../wails_windows_amd64.syso *> (Join-Path $auditQ 'native-syso.log')
$auditSysoExit=$LASTEXITCODE
Set-Location $auditCandidate
$env:CGO_ENABLED='0'
$env:GOOS='windows'
$env:GOARCH='amd64'
& go build -tags production -trimpath -buildvcs=false '-ldflags=-w -s -H windowsgui' -o (Join-Path $auditQ 'CodeMentorAuditNative.exe') . *> (Join-Path $auditQ 'native-build.log')
$auditBuildExit=$LASTEXITCODE
$auditExe=Join-Path $auditQ 'CodeMentorAuditNative.exe'
$auditExeHash='';$auditExeBytes=0
if(Test-Path -LiteralPath $auditExe){$auditExeHash=(Get-FileHash -Algorithm SHA256 -LiteralPath $auditExe).Hash;$auditExeBytes=(Get-Item -LiteralPath $auditExe).Length}
$auditOriginalHash=(Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $auditRoot 'bin\CodeMentor.exe')).Hash
[pscustomobject]@{status='completed';syso=$auditSysoExit;build=$auditBuildExit;sha256=$auditExeHash;bytes=$auditExeBytes;originalSha256=$auditOriginalHash;matchesOriginal=($auditExeHash -eq $auditOriginalHash);time=(Get-Date -Format o)} | ConvertTo-Json | Set-Content -Encoding UTF8 (Join-Path $auditQ 'native-build-status.json')
Get-Content -Raw (Join-Path $auditQ 'native-build-status.json')
