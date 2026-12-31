package search

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSubstringMatchAndRanking(t *testing.T) {
	// Case-insensitive substring match on basename.
	if _, ok := Match("DEEP", "deep.txt", "alpha/nested/deep.txt"); !ok {
		t.Fatalf("expected substring match for 'DEEP' on deep.txt")
	}
	// Substring match across relative path.
	if _, ok := Match("nested/deep", "deep.txt", "alpha/nested/deep.txt"); !ok {
		t.Fatalf("expected substring match for 'nested/deep' on alpha/nested/deep.txt")
	}
	// Non-contiguous fuzzy subsequence must NOT match in substring mode.
	if _, ok := Match("dpt", "deep.txt", "alpha/nested/deep.txt"); ok {
		t.Fatalf("unexpected match for non-contiguous 'dpt'")
	}

	// Exact/prefix basename match must outrank mid-name or parent-path substring match.
	sExact, ok1 := Match("main.go", "main.go", "scout/main.go")
	sPrefix, ok2 := Match("main", "main.go", "scout/main.go")
	sMiddle, ok3 := Match("main", "domain.go", "scout/domain.go")
	sPath, ok4 := Match("main", "readme.md", "main/readme.md")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("expected all to match (%v %v %v %v)", ok1, ok2, ok3, ok4)
	}
	if !(sExact > sPrefix && sPrefix > sMiddle && sMiddle > sPath) {
		t.Errorf("unexpected ranking: exact=%d prefix=%d middle=%d path=%d", sExact, sPrefix, sMiddle, sPath)
	}
}

func TestWalkRespectsMaxDepthAndHidden(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Create files at depths 1..6:
	// depth 1: item1.txt
	// depth 2: l1/item2.txt
	// depth 3: l1/l2/item3.txt
	// depth 4: l1/l2/l3/item4.txt
	// depth 5: l1/l2/l3/l4/item5.txt
	// depth 6: l1/l2/l3/l4/l5/item6.txt
	// hidden:  .secret/item_hidden.txt
	must(os.MkdirAll(filepath.Join(root, "l1", "l2", "l3", "l4", "l5"), 0o755))
	must(os.MkdirAll(filepath.Join(root, ".secret"), 0o755))
	files := []string{
		filepath.Join(root, "item1.txt"),
		filepath.Join(root, "l1", "item2.txt"),
		filepath.Join(root, "l1", "l2", "item3.txt"),
		filepath.Join(root, "l1", "l2", "l3", "item4.txt"),
		filepath.Join(root, "l1", "l2", "l3", "l4", "item5.txt"),
		filepath.Join(root, "l1", "l2", "l3", "l4", "l5", "item6.txt"),
		filepath.Join(root, ".secret", "item_hidden.txt"),
	}
	for _, f := range files {
		must(os.WriteFile(f, []byte("x"), 0o644))
	}

	// Default MaxDepth=5 finds item1..item5, excludes item6 (depth 6) and hidden files.
	p := Walk(context.Background(), Options{
		RootDir:    root,
		Query:      "item",
		ShowHidden: false,
		MaxDepth:   5,
	}, nil)
	if !p.Done {
		t.Fatalf("expected Done=true")
	}
	gotNames := map[string]bool{}
	for _, r := range p.Results {
		gotNames[r.Name] = true
	}
	for _, want := range []string{"item1.txt", "item2.txt", "item3.txt", "item4.txt", "item5.txt"} {
		if !gotNames[want] {
			t.Errorf("missing %q in MaxDepth=5 results: %+v", want, gotNames)
		}
	}
	if gotNames["item6.txt"] {
		t.Errorf("item6.txt at depth 6 should be excluded when MaxDepth=5")
	}
	if gotNames["item_hidden.txt"] {
		t.Errorf("item_hidden.txt should be excluded when ShowHidden=false")
	}

	// MaxDepth=6 with ShowHidden=true finds both item6.txt and item_hidden.txt.
	pAll := Walk(context.Background(), Options{
		RootDir:    root,
		Query:      "item",
		ShowHidden: true,
		MaxDepth:   6,
	}, nil)
	gotAll := map[string]bool{}
	for _, r := range pAll.Results {
		gotAll[r.Name] = true
	}
	if !gotAll["item6.txt"] || !gotAll["item_hidden.txt"] {
		t.Errorf("expected item6.txt and item_hidden.txt with MaxDepth=6 & ShowHidden=true, got %+v", gotAll)
	}

	// MaxDepth=2 finds only item1.txt and item2.txt (not item3.txt).
	pShallow := Walk(context.Background(), Options{
		RootDir:  root,
		Query:    "item",
		MaxDepth: 2,
	}, nil)
	gotShallow := map[string]bool{}
	for _, r := range pShallow.Results {
		gotShallow[r.Name] = true
	}
	if !gotShallow["item1.txt"] || !gotShallow["item2.txt"] || gotShallow["item3.txt"] {
		t.Errorf("MaxDepth=2 results = %+v, want only item1.txt and item2.txt", gotShallow)
	}
}

func TestWalkCancellation(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "alpha.txt"), []byte("a"), 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := Walk(ctx, Options{
		RootDir:  root,
		Query:    "alpha",
		MaxDepth: 5,
	}, nil)
	if p.Done {
		t.Errorf("cancelled walk should return Done=false")
	}
}

func TestWalkTruncationEmptyQueryAndCallback(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"foo_01.txt", "foo_02.txt", "foo_03.txt", "foo.txt", "my_foo_file.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Empty query returns Done=true with 0 results and invokes callback once.
	emptyCalls := 0
	pEmpty := Walk(context.Background(), Options{RootDir: root, Query: "   "}, func(p Progress) {
		emptyCalls++
	})
	if !pEmpty.Done || len(pEmpty.Results) != 0 || emptyCalls != 1 {
		t.Errorf("empty query = %+v calls=%d", pEmpty, emptyCalls)
	}

	// MaxResults=2 truncates results while preserving highest-ranked matches (foo.txt first).
	var last Progress
	p := Walk(context.Background(), Options{
		RootDir:    root,
		Query:      "foo",
		MaxDepth:   5,
		MaxResults: 2,
	}, func(upd Progress) {
		last = upd
	})
	if !p.Done || !last.Done || !p.Truncated || p.TotalHits != 5 || len(p.Results) != 2 {
		t.Fatalf("truncation result = %+v (last=%+v)", p, last)
	}
	if p.Results[0].Name != "foo.txt" {
		t.Errorf("top ranked match = %q, want foo.txt", p.Results[0].Name)
	}
}

func TestWalkRelativeRootAndPreCancelledNoCallback(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "target.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-cancelled context must return immediately without invoking callback.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := 0
	p := Walk(ctx, Options{RootDir: root, Query: ""}, func(Progress) { called++ })
	if p.Done || called != 0 {
		t.Errorf("pre-cancelled Walk: done=%v called=%d, want false & 0", p.Done, called)
	}

	// Relative RootDir must resolve to absolute AbsPath and file:/// URL.
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(cwd, root)
	if err != nil {
		t.Skipf("cannot form relative path to temp dir: %v", err)
	}
	pRel := Walk(context.Background(), Options{RootDir: rel, Query: "target"}, nil)
	if !pRel.Done || len(pRel.Results) != 1 {
		t.Fatalf("relative Walk = %+v, want 1 done result", pRel)
	}
	if !filepath.IsAbs(pRel.Results[0].AbsPath) {
		t.Errorf("AbsPath = %q, want absolute path", pRel.Results[0].AbsPath)
	}
	if wantURL := "file://" + filepath.Join(root, "target.txt"); pRel.Results[0].URL != wantURL {
		t.Errorf("URL = %q, want %q", pRel.Results[0].URL, wantURL)
	}

	// Empty query matches everything with score 0 (Walk handles empty queries before matching).
	if score, ok := Match("   ", "target.txt", "target.txt"); !ok || score != 0 {
		t.Errorf("Match(empty) = (%d, %v), want (0, true)", score, ok)
	}
}

func TestWalkSymlinkedRootAndScoreTiers(t *testing.T) {
	realRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(realRoot, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realRoot, "sub", "needle.txt"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkRoot := filepath.Join(t.TempDir(), "linked-root")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}

	// Searching inside a symlinked RootDir must descend and find matches.
	p := Walk(context.Background(), Options{RootDir: linkRoot, Query: "needle"}, nil)
	if !p.Done || len(p.Results) != 1 || p.Results[0].Name != "needle.txt" {
		t.Fatalf("Walk on symlinked root = %+v, want 1 match needle.txt", p)
	}

	// Empty RootDir returns Done with 0 results; nil ctx is tolerated.
	//lint:ignore SA1012 verify nil context guard
	pEmpty := Walk(nil, Options{RootDir: "", Query: "needle"}, nil)
	if !pEmpty.Done || len(pEmpty.Results) != 0 {
		t.Errorf("Walk empty root = %+v", pEmpty)
	}

	// Long filenames must never invert score tiers (exact > prefix > mid-name > path).
	longSuffix := strings.Repeat("x", 500)
	exact, ok1 := Match("abc", "abc", "abc")
	prefix, ok2 := Match("abc", "abc"+longSuffix, "abc"+longSuffix)
	mid, ok3 := Match("abc", "z_abc"+longSuffix, "z_abc"+longSuffix)
	pathOnly, ok4 := Match("abc", "other.txt", "abc/other.txt")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("expected all tier matches to succeed")
	}
	if !(exact > prefix && prefix > mid && mid > pathOnly) {
		t.Errorf("score tier inversion: exact=%d prefix=%d mid=%d path=%d", exact, prefix, mid, pathOnly)
	}
}

func TestWalkSortTieBreakersUnreadableAndPruning(t *testing.T) {
	root := t.TempDir()
	// Create enough matches to trigger the len(results) >= maxResults*2 pruning path.
	for _, name := range []string{"foo_b.txt", "foo_a.txt", "foo_cc.txt", "foo_d.txt", "foo_ee.txt", "foo_f.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if os.Geteuid() != 0 {
		locked := filepath.Join(root, "locked_foo")
		if err := os.Mkdir(locked, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	}

	p := Walk(context.Background(), Options{
		RootDir:    root,
		Query:      "foo",
		MaxDepth:   3,
		MaxResults: 2,
	}, nil)
	if !p.Done || !p.Truncated || len(p.Results) != 2 {
		t.Fatalf("pruned Walk = %+v, want Done/Truncated len=2", p)
	}
	if p.Results[0].Name != "foo_a.txt" || p.Results[1].Name != "foo_b.txt" {
		t.Errorf("tie-breaker order = [%s, %s], want [foo_a.txt, foo_b.txt]", p.Results[0].Name, p.Results[1].Name)
	}

	// Verify sortResults tie-breaks by name length when score and depth are equal.
	rs := []Result{
		{Name: "abcdef", RelPath: "abcdef", Score: 100, Depth: 1},
		{Name: "abc", RelPath: "abc", Score: 100, Depth: 1},
	}
	sortResults(rs)
	if rs[0].Name != "abc" {
		t.Errorf("sortResults length tie-breaker = %+v, want abc first", rs)
	}
}
