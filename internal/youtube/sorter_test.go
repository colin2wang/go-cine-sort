package youtube

import (
	"os"
	"path/filepath"
	"testing"

	"go-cine-sort/internal/config"
)

func TestPlanAppliesRenameRules(t *testing.T) {
	source := t.TempDir()
	target := filepath.Join(t.TempDir(), "archive")
	files := []string{
		"abc1 - Video One (20240101) [1080p].mp4",
		"abc2 - Video Two (20240102) [1080p].mkv",
		"Other - Video Three (20240103).mp4",
		"no-separator.mp4",
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(source, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rules := []config.UploaderRenameRule{
		{From: []string{"abc1", " abc2 "}, To: " abc "},
		{To: "   ", From: []string{"ignored"}},
	}
	result, err := Plan(source, target, rules)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Moves) != 3 {
		t.Fatalf("moves = %d, want 3: %+v", len(result.Moves), result.Moves)
	}
	if len(result.Unmatched) != 1 || result.Unmatched[0] != "no-separator.mp4" {
		t.Errorf("unmatched = %v", result.Unmatched)
	}
	byName := make(map[string]MovePlan, len(result.Moves))
	for _, mv := range result.Moves {
		byName[mv.Filename] = mv
	}
	wantFilenames := []string{
		"abc - Video One (20240101) [1080p].mp4",
		"abc - Video Two (20240102) [1080p].mkv",
	}
	for i, name := range files[:2] {
		mv, ok := byName[name]
		if !ok {
			t.Errorf("%s missing from moves", name)
			continue
		}
		if mv.Uploader == mv.DestUploader {
			t.Errorf("%s: uploader should be renamed", name)
		}
		if mv.DestUploader != "abc" {
			t.Errorf("%s: DestUploader = %q, want abc", name, mv.DestUploader)
		}
		if mv.DestFilename != wantFilenames[i] {
			t.Errorf("%s: DestFilename = %q, want %q", name, mv.DestFilename, wantFilenames[i])
		}
		if want := filepath.Join(target, "abc"); mv.DestDir != want {
			t.Errorf("%s: DestDir = %q, want %q", name, mv.DestDir, want)
		}
		if want := filepath.Join(target, "abc", wantFilenames[i]); mv.DestPath != want {
			t.Errorf("%s: DestPath = %q, want %q", name, mv.DestPath, want)
		}
	}
	other, ok := byName[files[2]]
	if !ok {
		t.Fatalf("%s missing from moves", files[2])
	}
	if other.DestUploader != "Other" || other.DestDir != filepath.Join(target, "Other") {
		t.Errorf("unmatched uploader should be kept: %+v", other)
	}
	if other.DestFilename != files[2] {
		t.Errorf("unmatched filename should be kept: %q", other.DestFilename)
	}
}

func TestPlanDetectsConflictAfterRename(t *testing.T) {
	source := t.TempDir()
	target := filepath.Join(t.TempDir(), "archive")
	name := "abc1 - Video.mp4"
	if err := os.WriteFile(filepath.Join(source, name), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "abc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "abc", name), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Plan(source, target, []config.UploaderRenameRule{{From: []string{"abc1"}, To: "abc"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Conflicts) != 1 || result.Conflicts[0] != name {
		t.Errorf("conflicts = %v, want [%s]", result.Conflicts, name)
	}
}

func TestSortUsesRenamedDestination(t *testing.T) {
	source := t.TempDir()
	target := filepath.Join(t.TempDir(), "archive")
	name := "abc1 - Video One.mp4"
	srcPath := filepath.Join(source, name)
	if err := os.WriteFile(srcPath, []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan, err := Plan(source, target, []config.UploaderRenameRule{{From: []string{"abc1"}, To: "abc"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Moves) != 1 {
		t.Fatalf("moves = %d, want 1", len(plan.Moves))
	}
	success, skipped, failed, err := Sort(plan.Moves, plan.Conflicts, ConflictSkip, nil)
	if err != nil || success != 1 || skipped != 0 || failed != 0 {
		t.Fatalf("Sort = (%d, %d, %d, %v)", success, skipped, failed, err)
	}
	wantDest := filepath.Join(target, "abc", "abc - Video One.mp4")
	if _, err := os.Stat(wantDest); err != nil {
		t.Errorf("file should be moved to renamed filename: %v", err)
	}
	if _, err := os.Stat(srcPath); !os.IsNotExist(err) {
		t.Errorf("source file should be removed: %v", err)
	}
}

func TestPlanDefaultsTargetToSource(t *testing.T) {
	source := t.TempDir()
	name := "abc1 - Video.mp4"
	if err := os.WriteFile(filepath.Join(source, name), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Plan(source, "   ", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Moves) != 1 {
		t.Fatalf("moves = %d, want 1", len(result.Moves))
	}
	wantDir := filepath.Join(source, "abc1")
	if got := result.Moves[0].DestDir; got != wantDir {
		t.Errorf("DestDir = %q, want source subfolder %q", got, wantDir)
	}
	if got := EffectiveTargetBase(source, ""); got != source {
		t.Errorf("EffectiveTargetBase = %q, want %q", got, source)
	}
	if got := EffectiveTargetBase(source, "  other  "); got != "other" {
		t.Errorf("explicit target should win, got %q", got)
	}
	if _, err := Plan("  ", "", nil); err == nil {
		t.Error("empty source directory should be rejected")
	}
}
