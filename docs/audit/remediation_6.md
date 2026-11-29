# CodeMentor Audit #6 시정 완료 보고서 (`remediation_6.md`)

**작성일:** 2026-11-29  
**대상 버전:** `v0.6.0` (Audit #6 `HOLD` 해소)  
**기준 보고서:** [docs/audit/audit_report_6.md](audit_report_6.md)  
**조치 범위:** Critical `1`건 (`SEC-F008`), Major `9`건 (`SEC-F009`~`SEC-F012`, `DBG-F011`~`DBG-F014`, `IMP-F011`), Cross-Pass Conflict `3`건 (`XPF-F003`~`XPF-F005`), Minor `9`건 (`SEC-F013`~`SEC-F015`, `DBG-F015`~`DBG-F019`, `IMP-F012`~`IMP-F014`) 전 항목 조치 완료 및 §10 재감사 체크리스트 회귀 테스트·전체 빌드/WebView2 게이트 통과

---

## 1. 감사 #6 발견별 시정 내역 (`file:line` 매트릭스)

### 1.1 P0 Critical & P1 Major 및 Cross-Pass Conflict

| ID | 심각도 | 조치 파일 및 정확한 위치 (`file:line`) | 핵심 구현·시정 내용 |
| --- | --- | --- | --- |
| **`SEC-F008`** | **Critical** | `internal/gitremote/askpass.go:39-40,58-190,254-312`<br>`internal/gitremote/runner.go:30-88,209,243` | 1. `StartAskPassServer`에 `AskPassMode`(`AskPassModeGitPAT`/`AskPassModeSSHPassphrase`), `expectedHost`, `expectedPort` 인자 추가 및 `validateGitPromptTarget`에서 Git 프롬프트 내 대상 URL을 `https://<expectedHost>`(비기본 포트 포함)와 대조해 불일치·미기재·HTTP 스킴 시 HTTP `403` 차단.<br>2. `runAskPassClientWithWriter`에서 `CODEMENTOR_ASKPASS_URL`의 `http` 스킴·`User == nil`·`Hostname() == "127.0.0.1"`·포트 `1..65535`·`/ask` 경로·쿼리/프래그먼트 부재 검증 및 HTTP 리다이렉트 전면 차단, `trimmed` + `'\n'` 분리 출력으로 `defer secret.ZeroBytes(raw)` 완전 소거 보장.<br>3. `buildBaseSecurityArgsAndEnv`에서 `.empty_gitconfig` 기반 `GIT_CONFIG_GLOBAL` 격리 및 `-c http.followRedirects=false`, `-c protocol.allow=never`, `-c protocol.ext.allow=never`, `-c protocol.file.allow=never`, `-c protocol.http.allow=never`, `-c protocol.https.allow=always`, `-c protocol.ssh.allow=always`, `-c filter.lfs.required=false` 강제. |
| **`SEC-F009`** | **Major** | `internal/gitremote/urlparse.go:19,55,131` | SCP-like·`ssh://` URL 양쪽에 제어문자 및 퍼센트 인코딩(`%`) 우회 차단을 적용하고 디코딩된 SSH 사용자명에 `reSafeSSHUser` (`^[A-Za-z0-9._-]{1,64}$`) 및 선행 `-` 금지를 강제. |
| **`SEC-F010`** | **Major** | `internal/gitremote/runner.go:362-447,479-518`<br>`internal/app/git_service.go:178` | `validateSSHHostPort`로 `reSafeHost` + 선행 `-`/제어문자 금지 및 포트 `1..65535` 검증. `ScanSSHHostKeyWithGitPath` 및 `ConfirmSSHHostKeyWithGitPath`에서 `"--"` 구분자 뒤 `normHost` 전달. `parseKeyscanLines`에서 반환 라인 `fields[0]` 호스트 토큰 일치 검증·`reKeyType` 검증 후 `knownHostToken(normHost, port)`로 정규화 기록. |
| **`SEC-F011` (`XPF-F004`)** | **Major** | `internal/gitremote/mirror.go:218-229,429-438,595-610`<br>`internal/app/git_service.go:244-295` | `SyncRepo`에서 `sizeBytes > maxBytes` 초과 시 `_ = m.DeleteCachedRepo(meta.RepoKey)`로 즉시 캐시·메타 폐기. `loadValidCachedMetaWithLimit`에서 재오픈 시에도 실제 캐시 용량 재검증(초과 시 `ErrCodeGitRepoTooLarge` + 폐기). `GitService.SwitchRemoteBranch`에서 기존 캐시 `SyncRepo` 실패 시 `OpenRemoteRepo` 폴백을 제거해 오류를 호출자에게 그대로 전파하고 용량 초과 시 연결 해제. |
| **`SEC-F012`** | **Major** | `internal/gitremote/diag.go:216,298-379`<br>`internal/app/git_service.go:37-55`<br>`internal/gitremote/runner.go:150` | `ValidateCustomGitPath`(로컬 절대경로, UNC/디바이스 `\\` 금지, 리파스/심볼릭 금지, 정규 파일, `git.exe`/`git` 파일명 고정)와 `ValidateSSHKeyPath` 구현. `GitService.SaveGitConfig`, `resolveGitExe`, `DiagnoseEnv`, `prepareHostBoundAuth` 전 경로에 일관 강제. |
| **`DBG-F011` (`XPF-F003`)** | **Major** | `internal/gitremote/runner.go:46-68,95-260,345-360`<br>`internal/gitremote/askpass.go:146-155`<br>`internal/gitremote/mirror.go:136-143,243-250,389-396,517-524` | 1. 모든 4개 Git 호출 경로에서 `prepareHostBoundAuth`를 `buildBaseSecurityArgsAndEnv`보다 먼저 실행해 인증 결과를 전달.<br>2. Vault 패스프레이즈가 등록된 `effectiveAuth == "ssh_key"` 경로에 한해 `-o BatchMode=no -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o NumberOfPasswordPrompts=0` + `SSH_ASKPASS_REQUIRE=force`를 설정하고 그 외 모든 경로는 `-o BatchMode=yes` 유지.<br>3. `-i <sshKeyPath> -o IdentitiesOnly=yes`는 `effectiveAuth == "ssh_key"`일 때만 주입.<br>4. `AskPassModeSSHPassphrase` 분리로 Windows 경로 내 `"username"` 문자열 오판(`"oauth2"` 반환) 제거 및 HostKey YES/NO 프롬프트 `403` 차단.<br>5. `resolveSSHKeyscanExe`에 `git.exe` 상위 디렉터리 기준 `../usr/bin/ssh-keyscan.exe` 폴백 추가. |
| **`DBG-F012`** | **Major** | `internal/app/bootstrap.go:192-215`<br>`internal/app/workspace_service.go:59,88,190`<br>`internal/app/git_service.go:117-165,183,248,311`<br>`internal/app/chat_service.go:401`<br>`internal/gitremote/mirror.go:194-200,317-340` | `Runtime.tryBeginWorkspaceTransition`/`isWorkspaceTransitioning` 직렬화 락으로 `OpenWorkspace`/`SelectWorkspace`/`CloseWorkspace`/`OpenRemoteRepo`/`SyncCurrentRemoteRepo`/`SwitchRemoteBranch`/`DeleteCachedRepo` 및 `SendMessage` 동시 경합 차단. `CloneOrOpenWithHooks`의 `onBeforeReplace` 훅으로 동일 캐시 재열기/교체 전 열린 `os.Root` 핸들을 먼저 닫고 `.old-*` 2단계 스왑(+ 실패 시 롤백) 적용. |
| **`DBG-F013`** | **Major** | `internal/app/chat_service.go:147,404-435,1081`<br>`frontend/src/components/Composer.svelte:110-117,243,495` | `Composer.svelte`의 `selectedSkills.length > 0` 단독 전송 계약과 백엔드 `SendMessage`/`EstimateTurnBudget` 계약을 일치시킴: `Prompt`·`AttachPaths`가 비어 있어도 유효한 활성 `ExplicitSkills`가 있으면 `formatExplicitSkillsPrompt`로 기본 지시를 합성 실행하고, 활성 스킬이 0건·미존재일 때는 오류로 거부. |
| **`DBG-F014`** | **Major** | `frontend/src/components/SkillAuthorModal.svelte:45,60,122-295,339-347,371-376,469-490,571-593`<br>`frontend/src/components/SettingsDrawer.svelte` | `parseRawSkillMarkdown` 및 `switchViewMode` 추가·연결로 `raw <-> form` 전환 시 YAML frontmatter·`metadataMap`·본문 편집 보존(파싱 오류 시 `raw` 탭 유지 + 오류 배너). `initialSkillName` 추적로 `editingExisting` 모드에서 `raw` 탭 `name:`을 타 스킬명으로 바꿀 시 `overwrite=false`를 강제해 `O_EXCL` 충돌 보호 복원. `pendingEnableAfterSave` 기억으로 `[기존 스킬 덮어쓰기]` vs `[기존 스킬 덮어쓰기 후 켜기]` 분기 일관화, `SettingsDrawer.svelte` `editSkill` 죽은 변수 제거 및 `SkillAuthorModal.svelte:372` TS 타입 narrowing 정리. |
| **`IMP-F011`** | **Major** | `spec.md:103,129-175,237,363,399,413-436,763,1203-1209,1237`<br>`DESIGN_DECISIONS.md:3,174-185`<br>`CHANGELOG.md:19-46`<br>`audit_roadmap.md:3-45,105-157`<br>`BUILD_GUIDE.md:1-19,76-139,161-236,321-325`<br>`IMPLEMENTATION_SUMMARY.md:10-35,89-111,158,244-262` | `spec.md` §10.4 말미 잘못 배치됐던 `Prefix Pinning`/캐싱/리치 렌더 블록을 §10.4 하단으로 원복(중복 0건 검증), §7(`GitService`), §8 디렉터리 트리, §10.7 Audit #6 보안/동작 계약, §11.2(`SkillDrafts`), §15(`v0.4.0`~`v0.6.0`), §17.4 URL 레닥션 동기화. `CHANGELOG.md` `SkillService` 메서드명(`SetSkillEnabled`, `ImportSkillFromDialog`, `OpenSkillFolder`) 교정 및 Audit #6 이력 추가. `DESIGN_DECISIONS.md` (`0.6.0` + `ADR-015`), `audit_roadmap.md` (`8`서비스/`72`메서드/`15`이벤트, v0.4~v0.6 게이트, `RISK-05..08`), `BUILD_GUIDE.md` (`8`서비스, `CODEMENTOR_ASKPASS_MODE`, `wails3 generate bindings -clean=true -ts -i`), `IMPLEMENTATION_SUMMARY.md` 1:1 정합. |

---

### 1.2 P2 Minor 보강 & 명세 확정 (`IMP-F014`)

| ID | 심각도 | 조치 파일 및 위치 (`file:line`) | 핵심 보강 내용 |
| --- | --- | --- | --- |
| **`SEC-F013`** | Minor | `internal/search/ssrf.go:222` | 5회 초과 리다이렉트 시 일반 에러 대신 `&SearchError{Code: ErrCodeSearchSSRF, Message: "redirect chain exceeds maximum 5 hops"}`를 반환해 `ProbeExtractURLRedirects`가 Fail-Closed 거부하도록 보강. |
| **`SEC-F014` (`XPF-F005`)** | Minor | `internal/skills/store.go:718,784,852`<br>`internal/app/handoff_service.go:148-165` | 1. `readBoundedRegularFile` (`Lstat` + `Open` + `f.Stat` + `os.SameFile` + `io.LimitReader`)로 `ImportFromPath` 64 KiB 조기 거부 및 TOCTOU 차단.<br>2. `HandoffService.OpenHandoffFolder`에서 `createIfMissing := ws.IsRemote()`로 분기해 빈 로컬 워크스페이스에 `_codementor_handoff/`를 선제 생성하지 않도록 ADR-003 준수. |
| **`SEC-F015`** | Minor | `internal/workspace/scanner.go:336-352`<br>`internal/secret/redactor.go:8,29` | 1. 원격 `BuildProjectMap` 헤더가 로컬 Windows 캐시 경로(`repos/<hash>`) 대신 `Grounding.TargetPath` (+ `branch`/`commit`)를 출력.<br>2. `reHTTPURLSingleToken`(`https://token@`) 및 `reSSHURLCreds`(`ssh://user:pass@`) 마스킹 추가(`ssh://git@` 표준 형식 보존). |
| **`IMP-F012`** | Minor | `internal/advisor/modes.go:271,273`<br>`internal/workspace/scanner.go:149,402`<br>`internal/app/handoff_service.go:202-210` | 1. Layer 1 프롬프트에 스킬(`10/64KiB`) 및 웹+스킬(`12/80KiB`, 웹 4회) 상한과 원격 `remote_handoffs/` 경로를 명시.<br>2. 원격 워크스페이스 `Summary.HandoffCount`에 `countRemoteHandoffDocs` 반영.<br>3. `DraftHandoffFromSession`이 원격 캐시 해시 대신 `RemoteRepoSlug`(또는 `TargetPath`) 사용. |
| **`IMP-F013`** | Minor | `frontend/src/lib/bridge.ts:161`<br>`frontend/src/App.svelte:782,1511`<br>`frontend/src/components/RemoteRepoModal.svelte:19,32,58`<br>`frontend/src/components/SettingsDrawer.svelte:159,781-935,1724` | 최근 원격 SSH TOFU 오류 시 `RemoteRepoModal`에 `initialUrl`·`initialBranch`·`initialSshPrompt` 즉시 전달. `Settings > Git` 변경 시 `gitDirty` 알림 및 PAT/패스프레이즈/연결 테스트 전 `saveGitSettingsInternal` 자동 저장·인라인 SSH TOFU 승인 카드(`parseSSHHostKeyPrompt`) 추가. |
| **`IMP-F014`** | Minor | `internal/advisor/loop.go:831`<br>`spec.md:399` | **정책 확정 (참고 축소 + 런타임 쓰기/셸 하드 차단)**: Read-Only 도구 집합은 본질적으로 무해하므로 `allowed-tools` 교집합 결과는 시스템/도구 응답 힌트(`[Allowed Read-Only Tools (advisory narrowed intersection; write/shell escalation blocked): ...]`)로 참고 전달하고, `create_handoff_doc`/`update_handoff_doc`(`SEC-F001`)·셸 실행 승격은 서버 런타임에서 계속 하드 차단하도록 `spec.md` §10.6과 `loop.go` 동작을 1:1 일치시킴. |
| **`DBG-F015`** | Minor | `internal/skills/store.go:145,300,358,522-565,739-870` | `SaveDraft`가 `path.Dir(normPath)` 중첩 디렉터리를 생성하고 `!overwrite` 중 실패 시 `rollbackNewDir`로 부분 생성 폴더 정리. `listSkillResourcesSafe`와 `ImportFromPath`가 깊이/엔트리 제한 내 재귀 순회(리파스 차단 유지) 및 중첩 `scripts/` 미러링 오류 전파 지원. |
| **`DBG-F016`** | Minor | `internal/workspace/scanner.go:389`<br>`internal/workspace/reader.go:224` | `BuildProjectMap` 엔트리 문서 스니펫 및 `SearchText` 매치 스니펫 바이트 상한 절단에 `TrimTrailingPartialUTF8` 적용. |
| **`DBG-F017`** | Minor | `internal/workspace/root_fs.go:101,163-169` | 원격 전용 `ComputeRemoteWorkspaceHash(host, repoSlug, branch)` 도입으로 DNS 호스트만 소문자화하고 `repoSlug`·`gitBranch` 대소문자를 보존해 `org/repo@Release` vs `org/repo@release` 해시 충돌 제거. |
| **`DBG-F018`** | Minor | `internal/session/session_store.go:101,132`<br>`internal/app/chat_service.go:615,707,758,774,822,860,1017-1115`<br>`frontend/src/components/MessageFeed.svelte:28,78-80,211`<br>`internal/handoff/store.go:315,321,348,353` | `ChatMessage.SkillDrafts []SkillDraftRecord` 영속화 및 `LoadSession`/`MessageFeed` UI 복원. `handoff.Store.Create`가 레지스트리 읽기·저장 실패 시 `_ = hoRoot.Remove(fileName)`로 고아 `.md` 파일 롤백 삭제. |
| **`DBG-F019`** | Minor | `frontend/src/App.svelte:132,521,817-848,1497,1514`<br>`frontend/src/components/RemoteRepoModal.svelte:22,46`<br>`frontend/src/components/SkillAuthorModal.svelte:13,63`<br>`frontend/src/components/SettingsDrawer.svelte:57,156,234-253`<br>`frontend/src/components/WorkspaceStrip.svelte:45-123` | `RemoteRepoModal`·`SkillAuthorModal`·`SettingsDrawer` `busy` 중 배경 클릭 및 `Escape` 닫힘 차단, `WorkspaceStrip` `branchReqSeq` + 대상 해시로 브랜치 팝오버 stale 응답 무시, `SettingsDrawer` 닫힐 때 미저장 시크릿(`rawKeyInput`, `searchKeyInputs`, `gitPatInputs`, `gitPassInputs`) 즉시 소거, 동기화/전환 실패 시 `handleWorkspaceMaybeDisconnected` 연동. |

---

## 2. Audit #6 §10 재감사 체크리스트 회귀 테스트 추가 현황

| 체크리스트 항목 | 추가된 테스트 / 검증 위치 | 검증 핵심 내용 |
| --- | --- | --- |
| **`SEC-F008`** | `internal/gitremote/gitremote_test.go`<br>`TestAskPassServerHostBindingModeSeparationAndClientHardening`<br>`TestGitSecurityFlagsAndSSHAskPassBatchModeSplit` | `AskPassServer` URL 누락·`http://`·`evil.example`·포트 불일치 `403` 차단, `http.followRedirects=false`·`protocol.allow=never`·`protocol.{ext,file,http}.allow=never`·`filter.lfs.required=false`·`GIT_CONFIG_GLOBAL` 검증, `runAskPassClientWithWriter` `http://127.0.0.1:80@evil.com/ask` 및 HTTP `302` 리다이렉트 차단. |
| **`SEC-F009`** | `internal/gitremote/gitremote_test.go`<br>`TestParseRepoURLSSHUserInjectionAndPercentBypass` | `ssh://git%20-oProxyCommand=x@...`, `%0a`, 선행 `-o...`, 허용 외 문자 SSH 사용자명·경로 거부. |
| **`SEC-F010`** | `internal/gitremote/gitremote_test.go`<br>`TestSSHKeyscanArgInjectionTokenValidationAndFallback` | `-f/etc/passwd`, 공백 포함 호스트, 포트 `0`/`-5`/`70000`에 대해 `ssh-keyscan` 미호출 즉시 거부, `--` 구분자 및 `parseKeyscanLines` `fields[0]` 호스트 토큰 일치 검증. |
| **`SEC-F011` (`XPF-F004`)** | `internal/gitremote/gitremote_test.go` `TestSyncRepoOversizeDeletesCacheAndRejectsReload`<br>`internal/app/app_test.go` `TestAppAudit6SecurityAndConcurrencyContracts` | `SyncRepo` 중 105 MiB 스파스 파일 생성 시 `ERR_GIT_REPO_TOO_LARGE` 반환 및 캐시·메타 삭제, `loadValidCachedMetaWithLimit` 재로드 거부, `SwitchRemoteBranch` `SyncRepo` 실패 시 `OpenRemoteRepo` 폴백 없이 오류 전파 및 기존 `main` 브랜치 유지. |
| **`SEC-F012`** | `internal/gitremote/gitremote_test.go` `TestValidateCustomGitPathAndSSHKeyPath`<br>`internal/app/app_test.go` `TestAppAudit6SecurityAndConcurrencyContracts` | `\\evil\share\git.exe`, `\\?\...`, `C:\Windows\System32\cmd.exe`, `..\git.exe` 및 UNC/누락 SSH 키 경로를 `SaveGitConfig`, `ValidateCustomGitPath`, `ValidateSSHKeyPath`, `resolveGitExe`에서 거부. |
| **`DBG-F011` (`XPF-F003`)** | `internal/gitremote/gitremote_test.go`<br>`TestGitSecurityFlagsAndSSHAskPassBatchModeSplit`<br>`TestAskPassServerHostBindingModeSeparationAndClientHardening`<br>`TestSSHKeyscanArgInjectionTokenValidationAndFallback` | `ssh_key`+패스프레이즈 시 `BatchMode=no`+`PasswordAuthentication=no`+`SSH_ASKPASS_REQUIRE=force`+`-i`, 패스프레이즈 미등록/기타 모드 시 `BatchMode=yes`, `anonymous` `-i` 미포함, `C:\Users\username\...` 경로 포함 시 SSH 패스프레이즈 정상 반환, Git for Windows `../usr/bin/ssh-keyscan.exe` 폴백 탐색. |
| **`DBG-F012`** | `internal/app/app_test.go`<br>`TestAppAudit6SecurityAndConcurrencyContracts` | 실제 Windows `os.OpenRoot` 마운트 상태에서 동일 원격 레포 `OpenRemoteRepo(cleanURL, "")` 재열기 성공, 전환 진행 중 동시 `SendMessage` 차단 및 `-race` 통과. |
| **`DBG-F013` / `DBG-F014`** | `internal/app/app_test.go` `TestAppAudit6SecurityAndConcurrencyContracts`<br>WebView2 `run_wv2_audit6.mjs` (`skillRawPreserved`) | `/skill` 단독 전송(`Prompt == ""`) 정상 실행 및 미등록 스킬 단독 전송 거부, `svelte-check` 0 errors, 실창 WebView2 `SkillAuthorModal` `raw -> form` 편집 보존 확인. |
| **P2 Minor (`SEC-F013`~`F015`, `DBG-F015`~`F018`, `IMP-F012`)** | `search_test.go`: `TestProbeExtractURLRedirectsBlocksMoreThanFiveHops`<br>`skills_test.go`: `TestImportFromPathEarlySizeCapAndNestedResources`<br>`workspace_test.go`: `TestRemoteBuildProjectMapUTF8SafeAndBranchCaseHash`<br>`secret_test.go`: `TestRedactorSingleTokenAndSSHCredentials`<br>`handoff_test.go`: `TestCreateRollbackRemovesOrphanFileOnRegistryFailure`<br>`app_test.go`: `TestSkillServiceAndChatIntegration`, `TestAppAudit6SecurityAndConcurrencyContracts` | 6홉 리다이렉트 `ERR_SEARCH_SSRF`, 100 KiB `SKILL.md` 조기 거부 + 중첩 `references/sub/`·`scripts/` + `!overwrite` 롤백, 원격 `BuildProjectMap` 경로 마스킹 + 한국어 UTF-8 안전 절단 + 브랜치 대소문자 해시 분리, 단일 토큰/`ssh://user:pass@` 레닥션, `handoff.Create` 실패 롤백, `ChatMessage.SkillDrafts` 영속화, `OpenHandoffFolder` 로컬 비선제 생성, 원격 `HandoffCount==1` & `RemoteRepoSlug` 검증. |

---

## 3. 전체 검증 게이트 실행 결과 (실제 관측 출력)

1. **Wails 바인딩 생성 (`wails3 generate bindings -clean=true -ts -i`)**:
   - `Processed: 275 Packages, 8 Services, 72 Methods, 9 Enums, 72 Models, 15 Events in 3.119109s.` (Exit `0`)
2. **정적 검사 (`go vet ./...`)**:
   - 경고 `0`건, Exit `0`.
3. **Go 단위·보안·회귀 테스트 (`go test -count=1 ./internal/...`)** — **13/13 패키지 PASS**:
   - `codementor/internal/advisor` (`3.034s`)
   - `codementor/internal/app` (`3.904s`)
   - `codementor/internal/gitremote` (`2.748s`)
   - `codementor/internal/handoff` (`1.173s`)
   - `codementor/internal/llm` (`2.151s`)
   - `codementor/internal/llm/catalog` (`2.215s`)
   - `codementor/internal/llm/multimodal` (`2.488s`)
   - `codementor/internal/llm/providers` (`2.313s`)
   - `codementor/internal/search` (`2.343s`)
   - `codementor/internal/secret` (`1.238s`)
   - `codementor/internal/session` (`1.405s`)
   - `codementor/internal/skills` (`2.124s`)
   - `codementor/internal/workspace` (`1.458s`)
4. **Go Race Detector (`C:\LocalDev\tools\mingw64\bin` 포함, `CGO_ENABLED=1 go test -race -count=1 ./internal/...`)** — **13/13 패키지 PASS (Data Race `0`건)**:
   - `advisor` (`3.698s`), `app` (`6.980s`), `gitremote` (`2.593s`), `handoff` (`1.927s`), `llm` (`2.175s`), `llm/catalog` (`2.440s`), `llm/multimodal` (`4.366s`), `llm/providers` (`2.530s`), `search` (`2.560s`), `secret` (`1.959s`), `session` (`2.236s`), `skills` (`2.872s`), `workspace` (`2.421s`).
5. **프론트엔드 검증 (`cd frontend; npm run check; npm test; npm run build`)**:
   - `npm run check` (`svelte-check`): `0 errors and 0 warnings`
   - `npm test` (`test-markdown.mjs`): `markdown.ts + DOMPurify(jsdom) verification PASS (40.66ms for tricky fences)` (`20.97ms` during `.\build.ps1`)
   - `npm run build` (`vite v8.4.0`): `✓ 1802 modules transformed`, Exit `0` (`32.15s` during `.\build.ps1`)
6. **프로덕션 통합 빌드 (`.\build.ps1`)**:
   - Exit `0` (`132.32s`), `Version metadata: 0.6.0` (`ProductName = CodeMentor`, `ProductVersion = 0.6.0`, `FileVersion = 0.6.0`)
   - **`bin\CodeMentor.exe` 크기:** `22,918,144` bytes (`21.86 MiB`)
   - **`bin\CodeMentor.exe` SHA-256:** `9FBA17A5E5C5139274408532262320B761058A5E909C75DD72F7A28B78414361`
7. **실빌드 `bin\CodeMentor.exe` `CODEMENTOR_ASKPASS_MODE=1` 스모크 (`smoke_askpass_audit6.mjs`)**:
   - Exit `0`: `{"matchOk":true,"matchLen":42,"spoofBlocked":true,"spoofCode":1,"redirBlocked":true,"redirCode":1}`
8. **격리 Edge WebView2 실창 레이아웃·동작 검증 (`run_wv2_audit6.mjs`, `420 × 680 px` 및 `360 × 540 px`)**:
   - Exit `0`: `{"ok":true,"anyOverflow":false,"repoPolluted":false,"patClearedAndHidden":true,"skillRawPreserved":true}`
   - `14/14` 측정 화면(`420_empty`, `420_remote_modal`, `420_remote_main`, `420_open_menu`, `420_handoff_remote`, `420_settings_git`, `420_skill_author_modal`, `360_settings_model`, `360_settings_search`, `360_settings_skills`, `360_settings_git`, `360_settings_general`, `360_remote_main`, `360_remote_modal`) 전원 `docOverflow: false`, `feedOverflow: false`, `drawerOverflow: false`, `settingsOverflow: false`, `modalOverflow: false`, `modalBodyOverflow: false`.

---

## 4. 기존 불변 감사 산출물 (`18`개 파일) 무수정 SHA-256 검증

`git status --short docs/audit/` 확인 결과 `docs/audit/audit_report_1..6.md`, `remediation_1..5.md`, `evidence/*`는 단 `1`바이트도 수정되지 않았습니다.

| 파일 경로 | 크기 (Bytes) | SHA-256 |
| --- | ---: | --- |
| `docs/audit/audit_report_1.md` | 19,496 | `0FA1BF5599C1C3C49CAA09C8D0BE396C38769E9AE525ECCB012E63C380BCDAE8` |
| `docs/audit/audit_report_2.md` | 16,784 | `8EED2C98691242A84013F21DC6CF2B38C4543EC4FB934DABF0C46C06174028F7` |
| `docs/audit/audit_report_3.md` | 11,143 | `44F3653D68CCF681F6302B927E496A9AAB2C2B9DA3D3BE708716D681F53A7045` |
| `docs/audit/audit_report_4.md` | 10,808 | `1A45B3E27152D96DE8AFCC027E6635F5ADC93E85C1F533FF83D245C00E24FCCC` |
| `docs/audit/audit_report_5.md` | 14,150 | `945D42A1982A3A0B98B5FEEF953BE546C359C35BD88E90FF63F83170A235E642` |
| `docs/audit/audit_report_6.md` | 83,700 | `5CE9D4C83586863A9B98745ED5D72800D05AD3C14C5F7CEB3C7B38CE4785664D` |
| `docs/audit/evidence/audit_1_functional_probes.patch` | 10,293 | `FE17C179DEAE9750E1709216E26CBC4371222283EECEABDD5A48A57585A919D6` |
| `docs/audit/evidence/audit_2_functional_probes.patch` | 11,278 | `D85F1DFC41D5DF89034E51D5028250107263B9A6FB6252F95D930E77AD249232` |
| `docs/audit/evidence/audit_2_webview.json` | 3,348 | `054D40E018FADCA84F4FA3EFE0762230E31EEE49C843BFD7528033584C78965B` |
| `docs/audit/evidence/audit_3_functional_probes.patch` | 8,742 | `65B8D743AA3EBF84C890710BB64AAEB60240E1C1A6F7A6D40CD314CDCA126DFC` |
| `docs/audit/evidence/audit_3_webview.json` | 1,639 | `A4D0AF7EF657C315013BBCF500A03743EF8ED0E34C67FE925477128C1AA932FF` |
| `docs/audit/evidence/audit_4_browser.json` | 1,322 | `50BC99581413D9AB80062D1FC37C2D751A5619B3CB2282E7BBEA70A2E9DCB7CB` |
| `docs/audit/evidence/audit_4_functional_probes.patch` | 9,620 | `E7937C904DFA458011CC94DA60EA2178284AB9710E001A613100D18C3F873827` |
| `docs/audit/remediation_1.md` | 24,482 | `BF1B15B925F5474D3E5D53A3C54D3D4160CBDE0A842E307B4D81A27698ECF1A1` |
| `docs/audit/remediation_2.md` | 23,291 | `B67EF5664928E2E5611ADC5E0622CACBBA3F1155C831B6056BBC99BFCD5A8C57` |
| `docs/audit/remediation_3.md` | 18,917 | `0B85CF0133E643E1ED4F8F1F06C975B3D5D42C50080C5691A99BB3F7EC16FCEA` |
| `docs/audit/remediation_4.md` | 22,131 | `622A0375268A657933079902741B2962750FB97C93FCD34CBC3A7E69391655A6` |
| `docs/audit/remediation_5.md` | 17,554 | `E45FC702FF0B04FD4DBB088F8DCC9BFEC737AE5F1839DF3F7F2046D348C87AF6` |
