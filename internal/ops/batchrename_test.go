package ops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlanBatchRenameRegexAndCaptureGroups(t *testing.T) {
	items := []BatchRenameItem{
		{URL: "file:///tmp/IMG_001.jpg", ParentURL: "file:///tmp", Name: "IMG_001.jpg"},
		{URL: "file:///tmp/IMG_002.jpg", ParentURL: "file:///tmp", Name: "IMG_002.jpg"},
		{URL: "file:///tmp/notes.txt", ParentURL: "file:///tmp", Name: "notes.txt"},
	}

	plan := PlanBatchRename(items, BatchRenameOptions{
		Search:        `^IMG_(\d+)\.jpg$`,
		Replace:       `photo_$1.jpeg`,
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    true,
	})
	if plan.PatternError != "" {
		t.Fatalf("unexpected PatternError: %s", plan.PatternError)
	}
	if plan.ChangedCount != 2 || plan.ErrorCount != 0 {
		t.Fatalf("ChangedCount=%d ErrorCount=%d, want 2 and 0", plan.ChangedCount, plan.ErrorCount)
	}
	if plan.Entries[0].NewName != "photo_001.jpeg" || !plan.Entries[0].Changed {
		t.Errorf("entry 0 = %+v", plan.Entries[0])
	}
	if plan.Entries[1].NewName != "photo_002.jpeg" || !plan.Entries[1].Changed {
		t.Errorf("entry 1 = %+v", plan.Entries[1])
	}
	if plan.Entries[2].NewName != "notes.txt" || plan.Entries[2].Changed {
		t.Errorf("entry 2 should be unchanged: %+v", plan.Entries[2])
	}
}

func TestPlanBatchRenameReplaceFirstAndCaseInsensitive(t *testing.T) {
	items := []BatchRenameItem{
		{URL: "file:///tmp/Foo_foo.txt", ParentURL: "file:///tmp", Name: "Foo_foo.txt"},
	}
	plan := PlanBatchRename(items, BatchRenameOptions{
		Search:        `(foo)`,
		Replace:       `bar_$1`,
		UseRegex:      true,
		CaseSensitive: false,
		ReplaceAll:    false,
	})
	if plan.Entries[0].NewName != "bar_Foo_foo.txt" {
		t.Errorf("replaceFirst case-insensitive = %q, want %q", plan.Entries[0].NewName, "bar_Foo_foo.txt")
	}
}

func TestPlanBatchRenameDetectsErrorsAndCollisions(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "taken.txt")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirURL := "file://" + dir

	// 1. Invalid regex.
	bad := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: dirURL, Name: "a.txt"},
	}, BatchRenameOptions{Search: "[unclosed", UseRegex: true})
	if bad.PatternError == "" {
		t.Errorf("expected PatternError for unclosed character class")
	}

	// 2. Duplicate target collision.
	dup := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: dirURL, Name: "a.txt"},
		{URL: dirURL + "/b.txt", ParentURL: dirURL, Name: "b.txt"},
	}, BatchRenameOptions{Search: `^[ab]`, Replace: "same", UseRegex: true, ReplaceAll: true})
	if dup.ErrorCount != 2 {
		t.Errorf("duplicate ErrorCount = %d, want 2 (%+v)", dup.ErrorCount, dup.Entries)
	}

	// 3. Invalid filename containing '/'.
	slash := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: dirURL, Name: "a.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "sub/a", UseRegex: true, ReplaceAll: true})
	if slash.ErrorCount != 1 || slash.Entries[0].Error == "" {
		t.Errorf("expected invalid name error for '/', got %+v", slash.Entries[0])
	}

	// 4. Existing file on disk outside the batch.
	clash := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: dirURL, Name: "a.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "taken", UseRegex: true, ReplaceAll: true})
	if clash.ErrorCount != 1 || clash.Entries[0].Error != "Already exists" {
		t.Errorf("expected 'Already exists' error, got %+v", clash.Entries[0])
	}
}

func TestBuildRenameStepsHandlesChainsAndCycles(t *testing.T) {
	// Chain: a->b, b->c must run b->c before a->b (zero temp files).
	chain := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: "file:///d/a.txt", ParentURL: "file:///d", Name: "a.txt"}, NewName: "b.txt", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/b.txt", ParentURL: "file:///d", Name: "b.txt"}, NewName: "c.txt", Changed: true},
		},
		ChangedCount: 2,
	}
	steps := buildRenameSteps(chain)
	if len(steps) != 2 || steps[0].fromURL != "file:///d/b.txt" || steps[1].fromURL != "file:///d/a.txt" {
		t.Errorf("chain steps = %+v, want b->c then a->b", steps)
	}

	// Cycle: a->b, b->a must stage through a temporary name (3 steps).
	cycle := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: "file:///d/a.txt", ParentURL: "file:///d", Name: "a.txt"}, NewName: "b.txt", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/b.txt", ParentURL: "file:///d", Name: "b.txt"}, NewName: "a.txt", Changed: true},
		},
		ChangedCount: 2,
	}
	cSteps := buildRenameSteps(cycle)
	if len(cSteps) != 3 {
		t.Fatalf("cycle steps = %+v, want 3 steps (stage, move, finish)", cSteps)
	}
}
