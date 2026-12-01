package handoff

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHandoffLazyCreationAndOExclProtection(t *testing.T) {
	wsDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "handoff_registry.json")
	store := NewStore(regPath)
	fixedTime := time.Date(2026, 11, 28, 21, 15, 10, 0, time.FixedZone("KST", 9*3600))

	// Before Create, _codementor_handoff must NOT exist.
	handoffDir := filepath.Join(wsDir, HandoffDirName)
	if _, err := os.Stat(handoffDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected lazy handoff dir not to exist initially")
	}

	// Pre-populate a file with the same name to verify O_CREATE|O_EXCL refuses overwrite.
	if err := os.MkdirAll(handoffDir, 0o755); err != nil {
		t.Fatal(err)
	}
	preExisting := filepath.Join(handoffDir, "2026-11-28_auth-review.md")
	if err := os.WriteFile(preExisting, []byte("DO NOT OVERWRITE"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_123",
		Slug:          "auth-review",
		Title:         "Auth Review",
		Content:       "new content",
		Now:           fixedTime,
	})
	if !errors.Is(err, ErrHandoffExists) {
		t.Fatalf("expected ErrHandoffExists from O_EXCL, got %v", err)
	}
	raw, _ := os.ReadFile(preExisting)
	if string(raw) != "DO NOT OVERWRITE" {
		t.Fatalf("pre-existing file was modified: %q", string(raw))
	}

	// Creating with a clean slug succeeds and writes to _codementor_handoff.
	created, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_123",
		Slug:          "design-notes",
		Title:         "Design Notes",
		Content:       "# Initial Handoff\n",
		Now:           fixedTime,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.RelPath != "_codementor_handoff/2026-11-28_design-notes.md" {
		t.Fatalf("unexpected RelPath: %q", created.RelPath)
	}
}

func TestHandoffOwnershipAndConflictDetection(t *testing.T) {
	wsDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "handoff_registry.json")
	store := NewStore(regPath)
	now := time.Date(2026, 11, 28, 21, 20, 0, 0, time.UTC)

	doc, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_abc",
		Slug:          "api-audit",
		Title:         "API Audit",
		Content:       "v1",
		Now:           now,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Unowned docID must fail.
	_, err = store.Update(UpdateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_abc",
		DocID:         "ho_unknown",
		Content:       "hijack",
	})
	if !errors.Is(err, ErrHandoffNotOwned) {
		t.Fatalf("expected ErrHandoffNotOwned, got %v", err)
	}

	// Normal update works.
	updated, err := store.Update(UpdateRequest{
		WorkspaceRoot:  wsDir,
		WorkspaceHash:  "ws_abc",
		DocID:          doc.DocID,
		Content:        "v2",
		ExpectedSHA256: doc.SHA256,
		Now:            now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("Update v2: %v", err)
	}
	if updated.Content != "v2" || updated.ExternalDrift {
		t.Fatalf("unexpected updated doc: %+v", updated)
	}

	// Simulate external modification on disk.
	diskPath := filepath.Join(wsDir, HandoffDirName, updated.FileName)
	if err := os.WriteFile(diskPath, []byte("edited externally"), 0o644); err != nil {
		t.Fatal(err)
	}

	list, err := store.List(wsDir, "ws_abc")
	if err != nil || len(list) != 1 || !list[0].ExternalDrift {
		t.Fatalf("expected ExternalDrift=true in List, got %+v err=%v", list, err)
	}
	readDoc, err := store.Read(wsDir, "ws_abc", doc.DocID)
	if err != nil || !readDoc.ExternalDrift {
		t.Fatalf("expected ExternalDrift=true in Read, got %+v err=%v", readDoc, err)
	}

	// Update without ForceAfterConflict must fail with ErrHandoffConflict.
	_, err = store.Update(UpdateRequest{
		WorkspaceRoot:  wsDir,
		WorkspaceHash:  "ws_abc",
		DocID:          doc.DocID,
		Content:        "v3",
		ExpectedSHA256: updated.SHA256,
	})
	if !errors.Is(err, ErrHandoffConflict) {
		t.Fatalf("expected ErrHandoffConflict, got %v", err)
	}

	// Update with ForceAfterConflict=true succeeds and clears ExternalDrift.
	forced, err := store.Update(UpdateRequest{
		WorkspaceRoot:      wsDir,
		WorkspaceHash:      "ws_abc",
		DocID:              doc.DocID,
		Content:            "v3",
		ExpectedSHA256:     updated.SHA256,
		ForceAfterConflict: true,
		Now:                now.Add(2 * time.Minute),
	})
	if err != nil || forced.ExternalDrift || forced.Content != "v3" {
		t.Fatalf("unexpected forced update result: %+v err=%v", forced, err)
	}

	// Delete rejects unowned docID and removes owned doc cleanly.
	if err := store.Delete(wsDir, "ws_abc", "ho_not_owned"); !errors.Is(err, ErrHandoffNotOwned) {
		t.Fatalf("expected ErrHandoffNotOwned on Delete, got %v", err)
	}
	if err := store.Delete(wsDir, "ws_abc", doc.DocID); err != nil {
		t.Fatalf("Delete owned doc: %v", err)
	}
	if _, err := os.Stat(diskPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file removed after Delete, stat err=%v", err)
	}
	afterDel, err := store.List(wsDir, "ws_abc")
	if err != nil || len(afterDel) != 0 {
		t.Fatalf("expected 0 docs after Delete, got %+v err=%v", afterDel, err)
	}
}

func TestInvalidSlugsAndDraftTemplate(t *testing.T) {
	for _, bad := range []string{"../hack", "UPPER", "bad space", "a", "-leading", "foo/bar"} {
		if err := ValidateSlug(bad); !errors.Is(err, ErrInvalidHandoffName) {
			t.Fatalf("expected ErrInvalidHandoffName for %q, got %v", bad, err)
		}
	}

	draft := DraftFromSession("SampleWebApi", "ho_1234", "Auth Review", []string{"internal/auth.go"}, "Body text", time.Unix(1795868110, 0).UTC())
	if !strings.Contains(draft, "generated_by: CodeMentor") || !strings.Contains(draft, "  - internal/auth.go") {
		t.Fatalf("unexpected draft template:\n%s", draft)
	}
}

func TestHandoffDeleteConflictAndWindowsJunctionDefense(t *testing.T) {
	wsDir := t.TempDir()
	store := NewStore(filepath.Join(t.TempDir(), "handoff_registry.json"))
	now := time.Date(2026, 11, 28, 22, 0, 0, 0, time.UTC)

	doc, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_del",
		Slug:          "delete-guard",
		Title:         "Delete Guard",
		Content:       "original content",
		Now:           now,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	diskPath := filepath.Join(wsDir, HandoffDirName, doc.FileName)
	if err := os.WriteFile(diskPath, []byte("externally tampered content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Delete without force rejects external modification and preserves both file and registry entry.
	if err := store.Delete(wsDir, "ws_del", doc.DocID); !errors.Is(err, ErrHandoffConflict) {
		t.Fatalf("expected ErrHandoffConflict on Delete, got %v", err)
	}
	if _, err := os.Stat(diskPath); err != nil {
		t.Fatalf("expected file preserved on conflict, stat err=%v", err)
	}
	if docs, err := store.List(wsDir, "ws_del"); err != nil || len(docs) != 1 {
		t.Fatalf("expected registry record preserved on conflict, got %+v err=%v", docs, err)
	}

	// DeleteWithOptions ForceAfterConflict=true succeeds and clears file and registry.
	if err := store.DeleteWithOptions(DeleteRequest{
		WorkspaceRoot:      wsDir,
		WorkspaceHash:      "ws_del",
		DocID:              doc.DocID,
		ForceAfterConflict: true,
	}); err != nil {
		t.Fatalf("ForceAfterConflict DeleteWithOptions: %v", err)
	}
	if _, err := os.Stat(diskPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected file removed after forced delete, got %v", err)
	}

	// On Windows, verify real unprivileged NTFS Junction as _codementor_handoff is blocked across all ops.
	if runtime.GOOS == "windows" {
		jParent := t.TempDir()
		outsideDir := filepath.Join(jParent, "outside_target")
		if err := os.MkdirAll(outsideDir, 0o755); err != nil {
			t.Fatal(err)
		}
		outsideFile := filepath.Join(outsideDir, "2026-11-28_keep.md")
		if err := os.WriteFile(outsideFile, []byte("keep me safe"), 0o644); err != nil {
			t.Fatal(err)
		}

		wsJDir := filepath.Join(jParent, "repo_junction")
		if err := os.MkdirAll(wsJDir, 0o755); err != nil {
			t.Fatal(err)
		}
		jHandoff := filepath.Join(wsJDir, HandoffDirName)
		out, cmdErr := exec.Command("cmd", "/c", "mklink", "/J", jHandoff, outsideDir).CombinedOutput()
		if cmdErr != nil {
			t.Fatalf("mklink /J failed: %v (%s)", cmdErr, string(out))
		}

		jStore := NewStore(filepath.Join(t.TempDir(), "j_reg.json"))
		if _, err := jStore.Create(CreateRequest{
			WorkspaceRoot: wsJDir,
			WorkspaceHash: "ws_j",
			Slug:          "escape-try",
			Title:         "Escape",
			Content:       "nope",
			Now:           now,
		}); !errors.Is(err, ErrSymlinkRejected) {
			t.Fatalf("expected ErrSymlinkRejected on junction Create, got %v", err)
		}
		if _, err := jStore.List(wsJDir, "ws_j"); !errors.Is(err, ErrSymlinkRejected) {
			t.Fatalf("expected ErrSymlinkRejected on junction List, got %v", err)
		}

		// Seed matching registry record to test Read, Update, Delete rejection as well.
		jStore.registry.mu.Lock()
		reg := RegistryFile{SchemaVersion: 1, Documents: []RegistryRecord{{
			DocID:         "ho_junc",
			WorkspaceHash: "ws_j",
			FileName:      "2026-11-28_keep.md",
			RelPath:       HandoffDirName + "/2026-11-28_keep.md",
			SHA256:        sha256Hex([]byte("keep me safe")),
		}}}
		_ = jStore.registry.saveLocked(reg)
		jStore.registry.mu.Unlock()

		if _, err := jStore.Read(wsJDir, "ws_j", "ho_junc"); !errors.Is(err, ErrSymlinkRejected) {
			t.Fatalf("expected ErrSymlinkRejected on junction Read, got %v", err)
		}
		if _, err := jStore.Update(UpdateRequest{
			WorkspaceRoot:      wsJDir,
			WorkspaceHash:      "ws_j",
			DocID:              "ho_junc",
			Content:            "overwrite",
			ForceAfterConflict: true,
		}); !errors.Is(err, ErrSymlinkRejected) {
			t.Fatalf("expected ErrSymlinkRejected on junction Update, got %v", err)
		}
		if err := jStore.DeleteWithOptions(DeleteRequest{
			WorkspaceRoot:      wsJDir,
			WorkspaceHash:      "ws_j",
			DocID:              "ho_junc",
			ForceAfterConflict: true,
		}); !errors.Is(err, ErrSymlinkRejected) {
			t.Fatalf("expected ErrSymlinkRejected on junction Delete, got %v", err)
		}

		rawOut, _ := os.ReadFile(outsideFile)
		if string(rawOut) != "keep me safe" {
			t.Fatalf("outside target modified via junction! got %q", string(rawOut))
		}
	}
}

func TestRemoteHandoffIsolationAndConflicts(t *testing.T) {
	clonedRepoDir := t.TempDir()
	remoteBaseDir := filepath.Join(t.TempDir(), "remote_handoffs")
	regFile := filepath.Join(t.TempDir(), "handoff_registry.json")
	store := NewStoreWithRemoteDir(regFile, remoteBaseDir)
	wsHash := "a1b2c3d4e5f60708"
	now := time.Date(2026, 11, 29, 17, 30, 0, 0, time.UTC)

	created, err := store.Create(CreateRequest{
		WorkspaceRoot: clonedRepoDir,
		WorkspaceHash: wsHash,
		IsRemote:      true,
		Slug:          "remote-review",
		Title:         "Remote Repo Review",
		Content:       "# Remote Review\nInitial notes.\n",
		Now:           now,
	})
	if err != nil {
		t.Fatalf("Create remote handoff: %v", err)
	}
	if !strings.HasPrefix(created.RelPath, "remote_handoffs/"+wsHash+"/") {
		t.Fatalf("expected remote RelPath prefix, got %q", created.RelPath)
	}

	// Ensure cloned repository directory was NEVER touched or polluted with _codementor_handoff.
	if _, err := os.Stat(filepath.Join(clonedRepoDir, HandoffDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cloned repo must remain clean without %s, got err=%v", HandoffDirName, err)
	}

	listed, err := store.ListForTarget(clonedRepoDir, wsHash, true)
	if err != nil || len(listed) != 1 || listed[0].DocID != created.DocID {
		t.Fatalf("ListForTarget remote failed: docs=%+v err=%v", listed, err)
	}

	// O_EXCL duplicate check on remote target.
	if _, err := store.Create(CreateRequest{
		WorkspaceRoot: clonedRepoDir,
		WorkspaceHash: wsHash,
		IsRemote:      true,
		Slug:          "remote-review",
		Title:         "Dup",
		Content:       "dup",
		Now:           now,
	}); !errors.Is(err, ErrHandoffExists) {
		t.Fatalf("expected ErrHandoffExists on duplicate remote create, got %v", err)
	}

	// Safe folder path resolution must point under remoteBaseDir/<wsHash>.
	folderPath, err := store.ResolveSafeFolderPath(clonedRepoDir, wsHash, true, false)
	if err != nil || !strings.HasPrefix(folderPath, filepath.Clean(remoteBaseDir)) {
		t.Fatalf("unexpected remote ResolveSafeFolderPath=%q err=%v", folderPath, err)
	}

	// Conflict detection works identically in remote_handoffs.
	diskFile := filepath.Join(remoteBaseDir, wsHash, created.FileName)
	if err := os.WriteFile(diskFile, []byte("externally edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(UpdateRequest{
		WorkspaceRoot:  clonedRepoDir,
		WorkspaceHash:  wsHash,
		IsRemote:       true,
		DocID:          created.DocID,
		Title:          "Updated",
		Content:        "new",
		ExpectedSHA256: created.SHA256,
		Now:            now,
	}); !errors.Is(err, ErrHandoffConflict) {
		t.Fatalf("expected ErrHandoffConflict on drifted remote handoff, got %v", err)
	}
}

func TestCreateRollbackRemovesOrphanFileOnRegistryFailure(t *testing.T) {
	wsDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "handoff_registry.json")
	if err := os.WriteFile(regPath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewStore(regPath)
	_, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "hash001",
		Slug:          "orphan-check",
		Title:         "Orphan Check",
		Content:       "should roll back",
		Now:           time.Now().UTC(),
	})
	if err == nil {
		t.Fatal("expected Create to fail on corrupt registry load")
	}
	hoDir := filepath.Join(wsDir, HandoffDirName)
	entries, rerr := os.ReadDir(hoDir)
	if rerr == nil && len(entries) != 0 {
		t.Fatalf("expected orphan markdown file rolled back, found %v", entries)
	}
}

func TestUpdateAndDeleteRollbackOnRegistrySaveFailure(t *testing.T) {
	wsDir := t.TempDir()
	regPath := filepath.Join(t.TempDir(), "handoff_registry.json")
	store := NewStore(regPath)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	created, err := store.Create(CreateRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_rb_01",
		Slug:          "rollback-doc",
		Title:         "Original Title",
		Content:       "Original body v1\n",
		Now:           now,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(regPath, 0o600)
	})

	// Make registry read-only so loadLocked succeeds but atomic saveLocked fails.
	if err := os.Chmod(regPath, 0o400); err != nil {
		t.Skipf("chmod read-only unsupported: %v", err)
	}
	if _, uerr := store.Update(UpdateRequest{
		WorkspaceRoot:  wsDir,
		WorkspaceHash:  "ws_rb_01",
		DocID:          created.DocID,
		Title:          "Should Rollback",
		Content:        "Corrupt v2 content\n",
		ExpectedSHA256: created.SHA256,
		Now:            now,
	}); uerr == nil {
		_ = os.Chmod(regPath, 0o600)
		t.Skipf("OS permitted overwriting chmod 0400 registry file; skipping read-only simulation")
	}

	_ = os.Chmod(regPath, 0o600)
	detAfterUpdateFail, err := store.Read(wsDir, "ws_rb_01", created.DocID)
	if err != nil || detAfterUpdateFail.ExternalDrift || detAfterUpdateFail.Content != "Original body v1\n" {
		t.Fatalf("FIN-F002: expected Update rollback leaving original disk content and no drift, got det=%+v err=%v", detAfterUpdateFail, err)
	}

	// Same atomic rollback check for DeleteWithOptions.
	_ = os.Chmod(regPath, 0o400)
	if derr := store.DeleteWithOptions(DeleteRequest{
		WorkspaceRoot: wsDir,
		WorkspaceHash: "ws_rb_01",
		DocID:         created.DocID,
	}); derr == nil {
		_ = os.Chmod(regPath, 0o600)
		t.Fatal("expected DeleteWithOptions to fail when registry saveLocked fails")
	}
	_ = os.Chmod(regPath, 0o600)
	detAfterDelFail, err := store.Read(wsDir, "ws_rb_01", created.DocID)
	if err != nil || detAfterDelFail.ExternalDrift || detAfterDelFail.Content != "Original body v1\n" {
		t.Fatalf("FIN-F002: expected Delete rollback restoring file on disk, got det=%+v err=%v", detAfterDelFail, err)
	}
}
