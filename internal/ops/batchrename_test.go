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

	// Nested child inside a renamed folder must move BEFORE the parent folder.
	nested := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: "file:///d/alpha", ParentURL: "file:///d", Name: "alpha", IsDir: true}, NewName: "alpha_new", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/alpha/child.txt", ParentURL: "file:///d/alpha", Name: "child.txt"}, NewName: "child_new.txt", Changed: true},
		},
		ChangedCount: 2,
	}
	nSteps := buildRenameSteps(nested)
	if len(nSteps) != 2 || nSteps[0].fromURL != "file:///d/alpha/child.txt" || nSteps[1].fromURL != "file:///d/alpha" {
		t.Errorf("nested steps = %+v, want child before parent", nSteps)
	}
}

func TestPlanBatchRenameLiteralModeAndSwappedBatch(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("2"), 0o644)
	dirURL := "file://" + dir

	// Swapping two selected files in the same batch must NOT flag "Already exists".
	swap := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: dirURL, Name: "a.txt"},
		{URL: dirURL + "/b.txt", ParentURL: dirURL, Name: "b.txt"},
	}, BatchRenameOptions{
		Search:        `^([ab])\.txt$`,
		Replace:       `$1.tmp`,
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    true,
	})
	if swap.ErrorCount != 0 || swap.ChangedCount != 2 {
		t.Errorf("batch rename errors=%d changed=%d", swap.ErrorCount, swap.ChangedCount)
	}

	// Literal mode does not interpret regex metacharacters or $1 capture groups.
	lit := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/foo.bar.txt", ParentURL: dirURL, Name: "foo.bar.txt"},
	}, BatchRenameOptions{
		Search:        ".",
		Replace:       "_$1_",
		UseRegex:      false,
		CaseSensitive: false,
		ReplaceAll:    false,
	})
	if lit.Entries[0].NewName != "foo_$1_bar.txt" {
		t.Errorf("literal replace first = %q, want foo_$1_bar.txt", lit.Entries[0].NewName)
	}

	litAll := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/Foo.FOO", ParentURL: dirURL, Name: "Foo.FOO"},
	}, BatchRenameOptions{
		Search:        "foo",
		Replace:       "bar",
		UseRegex:      false,
		CaseSensitive: false,
		ReplaceAll:    true,
	})
	if litAll.Entries[0].NewName != "bar.bar" {
		t.Errorf("literal case-insensitive replace all = %q, want bar.bar", litAll.Entries[0].NewName)
	}
}

func TestFileNameValidationAndJoinChildURL(t *testing.T) {
	for _, valid := range []string{"readme.md", ".hidden", "hello world.txt"} {
		if !IsValidFileName(valid) {
			t.Errorf("IsValidFileName(%q) = false, want true", valid)
		}
	}
	for _, invalid := range []string{"", "   ", ".", "..", "a/b", "foo\x00bar"} {
		if IsValidFileName(invalid) {
			t.Errorf("IsValidFileName(%q) = true, want false", invalid)
		}
	}
	if got := JoinChildURL("file:///tmp/dir", "hello world.txt"); got != "file:///tmp/dir/hello%20world.txt" {
		t.Errorf("JoinChildURL = %q", got)
	}
	if got := JoinChildURL("file:///tmp/my%20dir/", "sub file.txt"); got != "file:///tmp/my%20dir/sub%20file.txt" {
		t.Errorf("JoinChildURL encoded parent = %q", got)
	}
	if got := JoinChildURL("file:///tmp/dir (1)/gary's! *files*/", "file (2).txt"); got != "file:///tmp/dir%20(1)/gary's!%20*files*/file%20(2).txt" {
		t.Errorf("JoinChildURL sub-delims = %q", got)
	}
	if got := JoinChildURL("file:///tmp/dir%25281%2529/", "a%28b.txt"); got != "file:///tmp/dir%25281%2529/a%2528b.txt" {
		t.Errorf("JoinChildURL literal percent = %q", got)
	}
	if got := parentURLOf("file:///tmp/dir (1)/gary's! *files*/file (a).txt"); got != "file:///tmp/dir%20(1)/gary's!%20*files*" {
		t.Errorf("parentURLOf sub-delims = %q", got)
	}
}

func TestPlanBatchRenameFallbackParentAndNormalizedURLs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirURL := "file://" + dir

	// Empty ParentURL should still detect disk collisions via parentURLOf.
	clash := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/a.txt", ParentURL: "", Name: "a.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "existing", ReplaceAll: true})
	if clash.ErrorCount != 1 || clash.Entries[0].Error != "Already exists" {
		t.Errorf("fallback parent disk collision = %+v", clash.Entries[0])
	}

	// Trailing slashes on directory URLs in batchSources must not cause false "Already exists".
	subA := filepath.Join(dir, "dir_a")
	subB := filepath.Join(dir, "dir_b")
	if err := os.MkdirAll(subA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(subB, 0o755); err != nil {
		t.Fatal(err)
	}
	dup := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/dir_a/", ParentURL: dirURL + "/", Name: "dir_a", IsDir: true},
		{URL: dirURL + "/dir_b/", ParentURL: dirURL + "/", Name: "dir_b", IsDir: true},
	}, BatchRenameOptions{
		Search:        `^dir_a$`,
		Replace:       "dir_b",
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    true,
	})
	if dup.ErrorCount != 1 || dup.Entries[0].Error != "Duplicate name" {
		t.Errorf("duplicate normalized dirs = %+v, want 1 Duplicate name error", dup.Entries)
	}

	// Trailing slashes on directory URLs in batchSources must not cause false "Already exists"
	// when chaining dir_a -> dir_a_2 and dir_a_2 -> dir_a_2_2.
	subA2 := filepath.Join(dir, "dir_a_2")
	if err := os.MkdirAll(subA2, 0o755); err != nil {
		t.Fatal(err)
	}
	chainDirs := PlanBatchRename([]BatchRenameItem{
		{URL: dirURL + "/dir_a/", ParentURL: dirURL + "/", Name: "dir_a", IsDir: true},
		{URL: dirURL + "/dir_a_2/", ParentURL: dirURL + "/", Name: "dir_a_2", IsDir: true},
	}, BatchRenameOptions{
		Search:        "dir_a",
		Replace:       "dir_a_2",
		UseRegex:      false,
		CaseSensitive: true,
		ReplaceAll:    false,
	})
	if chainDirs.ErrorCount != 0 || chainDirs.ChangedCount != 2 {
		t.Errorf("chainDirs normalized = errors:%d changed:%d (%+v)", chainDirs.ErrorCount, chainDirs.ChangedCount, chainDirs.Entries)
	}

	if got := parentURLOf("file:///"); got != "" {
		t.Errorf("parentURLOf(file:///) = %q, want empty", got)
	}
	if got := parentURLOf("file:///a.txt"); got != "file:///" {
		t.Errorf("parentURLOf(file:///a.txt) = %q, want file:///", got)
	}
	if got := parentURLOf("sftp://host/home/user/doc.txt"); got != "sftp://host/home/user" {
		t.Errorf("parentURLOf(sftp) = %q", got)
	}
}

func TestBatchRenameNestedChainCycleErroredTargetAndLongName(t *testing.T) {
	// 1. Nested folder rename + child chain must finish ALL child moves before moving parent.
	nestedChain := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: "file:///d/a", ParentURL: "file:///d", Name: "a", IsDir: true}, NewName: "a_new", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/a/1.txt", ParentURL: "file:///d/a", Name: "1.txt"}, NewName: "2.txt", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/a/2.txt", ParentURL: "file:///d/a", Name: "2.txt"}, NewName: "3.txt", Changed: true},
		},
		ChangedCount: 3,
	}
	steps := buildRenameSteps(nestedChain)
	if len(steps) != 3 {
		t.Fatalf("nestedChain steps = %+v, want 3", steps)
	}
	if steps[2].fromURL != "file:///d/a" {
		t.Errorf("parent folder must be renamed last, got order: %+v", steps)
	}

	// 2. Nested folder rename + child swap cycle must finish ALL child cycle steps before parent.
	nestedCycle := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: "file:///d/a", ParentURL: "file:///d", Name: "a", IsDir: true}, NewName: "a_new", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/a/x.txt", ParentURL: "file:///d/a", Name: "x.txt"}, NewName: "y.txt", Changed: true},
			{Item: BatchRenameItem{URL: "file:///d/a/y.txt", ParentURL: "file:///d/a", Name: "y.txt"}, NewName: "x.txt", Changed: true},
		},
		ChangedCount: 3,
	}
	cSteps := buildRenameSteps(nestedCycle)
	if len(cSteps) != 4 || cSteps[3].fromURL != "file:///d/a" {
		t.Errorf("nestedCycle steps = %+v, want 3 child steps then parent", cSteps)
	}

	// 3. Long filename (>245 chars) in a swap cycle must stage with a short temp name without hanging.
	dir := t.TempDir()
	bBuf := make([]byte, 240)
	for i := range bBuf {
		bBuf[i] = 'z'
	}
	longA := "a_" + string(bBuf)
	longB := "b_" + string(bBuf)
	_ = os.WriteFile(filepath.Join(dir, longA), []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, longB), []byte("2"), 0o644)
	dirURL := "file://" + dir
	longCycle := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: dirURL + "/" + longA, ParentURL: dirURL, Name: longA}, NewName: longB, Changed: true},
			{Item: BatchRenameItem{URL: dirURL + "/" + longB, ParentURL: dirURL, Name: longB}, NewName: longA, Changed: true},
		},
		ChangedCount: 2,
	}
	lSteps := buildRenameSteps(longCycle)
	if len(lSteps) != 3 || len(lSteps[0].newName) > 64 {
		t.Errorf("longCycle staging step should use short temp name, got %+v", lSteps)
	}

	// 4. Target colliding with an errored batch item must be flagged "Already exists"
	// (p -> pp, pp -> ppp where ppp exists on disk: pp errors, so p must also error).
	errDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(errDir, "p"), []byte("1"), 0o644)
	_ = os.WriteFile(filepath.Join(errDir, "pp"), []byte("2"), 0o644)
	_ = os.WriteFile(filepath.Join(errDir, "ppp"), []byte("3"), 0o644)
	errURL := "file://" + errDir
	chainCollision := PlanBatchRename([]BatchRenameItem{
		{URL: errURL + "/p", ParentURL: errURL, Name: "p"},
		{URL: errURL + "/pp", ParentURL: errURL, Name: "pp"},
	}, BatchRenameOptions{
		Search:        "p",
		Replace:       "pp",
		UseRegex:      false,
		CaseSensitive: true,
		ReplaceAll:    false,
	})
	if chainCollision.ErrorCount != 2 || chainCollision.Entries[0].Error != "Already exists" || chainCollision.Entries[1].Error != "Already exists" {
		t.Errorf("errored-target chain collision = %+v, want both Already exists", chainCollision.Entries)
	}

	// 5. IsValidFileName whitespace around dots and JoinChildURL edge cases.
	for _, bad := range []string{" . ", " .. "} {
		if IsValidFileName(bad) {
			t.Errorf("IsValidFileName(%q) = true, want false", bad)
		}
	}
	if got := JoinChildURL("file://", "foo.txt"); got != "file:///foo.txt" {
		t.Errorf("JoinChildURL(file://, foo.txt) = %q, want file:///foo.txt", got)
	}
	if got := JoinChildURL("file:///tmp/dir?q=1#frag", "a.txt"); got != "file:///tmp/dir/a.txt" {
		t.Errorf("JoinChildURL with query/frag = %q, want file:///tmp/dir/a.txt", got)
	}

	// 6. Cascading collision on remote (non-local) URLs:
	//    When a.txt and d.txt rename to unchanged b.txt, both fail with Duplicate name.
	remoteCascade := PlanBatchRename([]BatchRenameItem{
		{URL: "sftp://host/dir/a.txt", ParentURL: "sftp://host/dir", Name: "a.txt"},
		{URL: "sftp://host/dir/b.txt", ParentURL: "sftp://host/dir", Name: "b.txt"},
		{URL: "sftp://host/dir/d.txt", ParentURL: "sftp://host/dir", Name: "d.txt"},
	}, BatchRenameOptions{
		Search:        `^(a|b|d)\.txt$`,
		Replace:       `b.txt`,
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    true,
	})
	if remoteCascade.ErrorCount != 2 || remoteCascade.Entries[0].Error != "Duplicate name" || remoteCascade.Entries[2].Error != "Duplicate name" {
		t.Errorf("remote duplicate ErrorCount = %d, want 2 (%+v)", remoteCascade.ErrorCount, remoteCascade.Entries)
	}
	// Specifically: a -> b, b -> c, d -> c (only b and d duplicate c; a targets b).
	remoteChain := PlanBatchRename([]BatchRenameItem{
		{URL: "sftp://host/dir/1", ParentURL: "sftp://host/dir", Name: "1"},
		{URL: "sftp://host/dir/11", ParentURL: "sftp://host/dir", Name: "11"},
		{URL: "sftp://host/dir/2", ParentURL: "sftp://host/dir", Name: "2"},
	}, BatchRenameOptions{
		Search:        `^(1|2)`,
		Replace:       `11`,
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    false,
	})
	// 1 -> 11, 11 -> 111, 2 -> 11 (1 and 2 duplicate 11; 11 succeeds -> 2 errors).
	if remoteChain.ErrorCount != 2 || remoteChain.Entries[0].Error != "Duplicate name" || remoteChain.Entries[2].Error != "Duplicate name" {
		t.Errorf("remoteChain = %+v", remoteChain.Entries)
	}
	// Now make 11 and 22 duplicate "111", while 1 targets "11":
	// 11 -> 111 (Duplicate), 21 -> 111 (Duplicate), 1 -> 11 (must fail with Already exists!).
	remoteStay := PlanBatchRename([]BatchRenameItem{
		{URL: "sftp://host/dir/a", ParentURL: "sftp://host/dir", Name: "a"},
		{URL: "sftp://host/dir/aa", ParentURL: "sftp://host/dir", Name: "aa"},
		{URL: "sftp://host/dir/ba", ParentURL: "sftp://host/dir", Name: "ba"},
	}, BatchRenameOptions{
		Search:        `^[ab]`,
		Replace:       `aa`,
		UseRegex:      true,
		CaseSensitive: true,
		ReplaceAll:    false,
	})
	// a -> aa, aa -> aaa (Duplicate), ba -> aaa (Duplicate) => aa stays at aa => a -> aa must error!
	if remoteStay.ErrorCount != 3 ||
		remoteStay.Entries[0].Error != "Already exists" ||
		remoteStay.Entries[1].Error != "Duplicate name" ||
		remoteStay.Entries[2].Error != "Duplicate name" {
		t.Errorf("remoteStay cascading collision = %+v, want [Already exists, Duplicate name, Duplicate name]", remoteStay.Entries)
	}

	// 7. No-match regex replace-first and case-sensitive literal replace-first.
	noMatch := PlanBatchRename([]BatchRenameItem{
		{URL: "file:///d/alpha.txt", ParentURL: "file:///d", Name: "alpha.txt"},
	}, BatchRenameOptions{Search: "zzz", Replace: "yyy", UseRegex: true, CaseSensitive: true, ReplaceAll: false})
	if noMatch.ChangedCount != 0 || noMatch.Entries[0].NewName != "alpha.txt" {
		t.Errorf("regex replace-first no match = %+v", noMatch.Entries[0])
	}
	csLit := PlanBatchRename([]BatchRenameItem{
		{URL: "file:///d/a_a_a.txt", ParentURL: "file:///d", Name: "a_a_a.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "b", UseRegex: false, CaseSensitive: true, ReplaceAll: false})
	if csLit.Entries[0].NewName != "b_a_a.txt" {
		t.Errorf("case-sensitive literal replace-first = %q, want b_a_a.txt", csLit.Entries[0].NewName)
	}

	// 8. Additional edge cases: empty Search, case-insensitive literal ReplaceAll & no-match,
	//    parentURLOf edge cases, and cycle staging avoiding a scheduled dstURL named .scout-batch-rename-1.
	emptyPlan := PlanBatchRename([]BatchRenameItem{{URL: "file:///d/a", Name: "a"}}, BatchRenameOptions{Search: ""})
	if emptyPlan.ChangedCount != 0 || emptyPlan.ErrorCount != 0 {
		t.Errorf("empty search plan = %+v", emptyPlan)
	}
	ciAll := PlanBatchRename([]BatchRenameItem{
		{URL: "file:///d/AaA.txt", ParentURL: "file:///d", Name: "AaA.txt"},
		{URL: "file:///d/zzz.txt", ParentURL: "file:///d", Name: "zzz.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "b", UseRegex: false, CaseSensitive: false, ReplaceAll: true})
	if ciAll.Entries[0].NewName != "bbb.txt" || ciAll.Entries[1].NewName != "zzz.txt" {
		t.Errorf("ci literal replace-all = %+v", ciAll.Entries)
	}
	ciNone := PlanBatchRename([]BatchRenameItem{
		{URL: "file:///d/zzz.txt", ParentURL: "file:///d", Name: "zzz.txt"},
	}, BatchRenameOptions{Search: "a", Replace: "b", UseRegex: false, CaseSensitive: false, ReplaceAll: false})
	if ciNone.Entries[0].NewName != "zzz.txt" {
		t.Errorf("ci literal no-match = %+v", ciNone.Entries)
	}
	if got := parentURLOf(""); got != "" {
		t.Errorf("parentURLOf('') = %q, want empty", got)
	}
	if got := parentURLOf("sftp://host"); got != "" {
		t.Errorf("parentURLOf(sftp://host) = %q, want empty", got)
	}
	if got := parentURLOf("file:///"); got != "" {
		t.Errorf("parentURLOf(root) = %q, want empty", got)
	}
	if got := parentURLOf("sftp://host/top"); got != "sftp://host/" {
		t.Errorf("parentURLOf(sftp://host/top) = %q, want sftp://host/", got)
	}

	// Staging temp name must skip ".scout-batch-rename-1" if another move in the
	// same plan already targeted that name (or it exists on disk).
	tmpDir := t.TempDir()
	tmpURL := "file://" + tmpDir
	conflictPlan := BatchRenamePlan{
		Entries: []BatchRenamePreview{
			{Item: BatchRenameItem{URL: tmpURL + "/x", ParentURL: tmpURL, Name: "x"}, NewName: ".scout-batch-rename-1", Changed: true},
			{Item: BatchRenameItem{URL: tmpURL + "/a", ParentURL: tmpURL, Name: "a"}, NewName: "b", Changed: true},
			{Item: BatchRenameItem{URL: tmpURL + "/b", ParentURL: tmpURL, Name: "b"}, NewName: "a", Changed: true},
			{Item: BatchRenameItem{URL: "file:///", ParentURL: "", Name: "root"}, NewName: "other", Changed: true},
			{Item: BatchRenameItem{URL: tmpURL + "/same", ParentURL: tmpURL, Name: "same"}, NewName: "same", Changed: true},
		},
	}
	cSteps2 := buildRenameSteps(conflictPlan)
	for _, st := range cSteps2 {
		if st.staging && st.newName == ".scout-batch-rename-1" {
			t.Errorf("staging step collided with scheduled dstURL .scout-batch-rename-1: %+v", cSteps2)
		}
	}
}
