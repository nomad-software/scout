package ops

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unsafe"

	"github.com/nomad-software/scout/internal/bridge"
)

// BatchRenameItem describes one selected file or directory for batch renaming.
type BatchRenameItem struct {
	URL       string
	ParentURL string
	Name      string
	IsDir     bool
}

// BatchRenameOptions controls how search and replace transforms item names.
type BatchRenameOptions struct {
	Search        string
	Replace       string
	UseRegex      bool
	CaseSensitive bool
	ReplaceAll    bool
}

// BatchRenamePreview describes the planned rename outcome for one item.
type BatchRenamePreview struct {
	Item    BatchRenameItem
	NewName string
	Changed bool
	Error   string
}

// BatchRenamePlan holds the full validated preview for a batch rename operation.
type BatchRenamePlan struct {
	Entries      []BatchRenamePreview
	ChangedCount int
	ErrorCount   int
	PatternError string
}

// PlanBatchRename computes and validates new names for items under opts.
// Regex mode supports standard Go regexp syntax and capture groups ($1, $2, ${1}, ...).
func PlanBatchRename(items []BatchRenameItem, opts BatchRenameOptions) BatchRenamePlan {
	plan := BatchRenamePlan{
		Entries: make([]BatchRenamePreview, len(items)),
	}
	for i, it := range items {
		plan.Entries[i] = BatchRenamePreview{
			Item:    it,
			NewName: it.Name,
		}
	}
	if opts.Search == "" || len(items) == 0 {
		return plan
	}

	var re *regexp.Regexp
	if opts.UseRegex {
		pat := opts.Search
		if !opts.CaseSensitive {
			pat = "(?i)" + pat
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			msg := strings.TrimPrefix(err.Error(), "error parsing regexp: ")
			plan.PatternError = msg
			return plan
		}
	} else if !opts.CaseSensitive {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(opts.Search))
	}

	// Track normalized parent and source URLs in the batch.
	parents := make([]string, len(items))
	normURLs := make([]string, len(items))
	for i, it := range items {
		normURL := bridge.NormalizeLocationURL(it.URL)
		normURLs[i] = normURL
		parent := bridge.NormalizeLocationURL(it.ParentURL)
		if parent == "" {
			parent = parentURLOf(normURL)
		}
		parents[i] = parent
	}

	// Compute transformed names and detect invalid names.
	targetKey := func(parentURL, name string) string {
		return parentURL + "\x00" + name
	}
	targetCounts := make(map[string]int, len(items))
	movingSources := make(map[string]bool, len(items))

	for i := range plan.Entries {
		e := &plan.Entries[i]
		var newName string
		if opts.UseRegex {
			if opts.ReplaceAll {
				newName = re.ReplaceAllString(e.Item.Name, opts.Replace)
			} else {
				newName = replaceFirstRegex(re, e.Item.Name, opts.Replace)
			}
		} else {
			newName = replaceLiteral(e.Item.Name, opts.Search, opts.Replace, re, opts.ReplaceAll)
		}
		e.NewName = newName
		e.Changed = newName != e.Item.Name
		if e.Changed && !IsValidFileName(newName) {
			e.Error = "Invalid name"
		}
		if e.Changed && e.Error == "" {
			targetCounts[targetKey(parents[i], e.NewName)]++
			if normURLs[i] != "" {
				movingSources[normURLs[i]] = true
			}
		} else {
			// Unchanged or errored items stay at their original name.
			targetCounts[targetKey(parents[i], e.Item.Name)]++
		}
	}

	// Detect collisions among targets in the same parent folder or with existing
	// files outside the moving set. Iterate to a fixpoint so an item that fails
	// (and therefore stays at its original URL) also flags any item trying to
	// move into that source URL on both local and remote KIO filesystems.
	unmovedSources := make(map[string]bool)
	for {
		newlyErrored := false
		for i := range plan.Entries {
			e := &plan.Entries[i]
			if !e.Changed || e.Error != "" {
				continue
			}
			if targetCounts[targetKey(parents[i], e.NewName)] > 1 {
				e.Error = "Duplicate name"
				delete(movingSources, normURLs[i])
				if normURLs[i] != "" {
					unmovedSources[normURLs[i]] = true
				}
				newlyErrored = true
				continue
			}
			if parents[i] != "" {
				destURL := bridge.NormalizeLocationURL(JoinChildURL(parents[i], e.NewName))
				if !movingSources[destURL] {
					exists := unmovedSources[destURL]
					if !exists {
						if localPath, ok := bridge.LocalPath(destURL); ok {
							if _, err := os.Lstat(localPath); err == nil {
								exists = true
							}
						}
					}
					if exists {
						e.Error = "Already exists"
						delete(movingSources, normURLs[i])
						if normURLs[i] != "" {
							unmovedSources[normURLs[i]] = true
						}
						newlyErrored = true
					}
				}
			}
		}
		if !newlyErrored {
			break
		}
	}

	for _, e := range plan.Entries {
		if e.Changed {
			plan.ChangedCount++
		}
		if e.Error != "" {
			plan.ErrorCount++
		}
	}
	return plan
}

func replaceFirstRegex(re *regexp.Regexp, src, repl string) string {
	loc := re.FindStringSubmatchIndex(src)
	if loc == nil {
		return src
	}
	expanded := re.ExpandString(nil, repl, src, loc)
	return src[:loc[0]] + string(expanded) + src[loc[1]:]
}

func replaceLiteral(src, search, repl string, ciRe *regexp.Regexp, replaceAll bool) string {
	if ciRe == nil {
		if replaceAll {
			return strings.ReplaceAll(src, search, repl)
		}
		return strings.Replace(src, search, repl, 1)
	}
	// Case-insensitive literal replacement via precompiled quoted regex without $ expansion.
	if replaceAll {
		return ciRe.ReplaceAllLiteralString(src, repl)
	}
	loc := ciRe.FindStringIndex(src)
	if loc == nil {
		return src
	}
	return src[:loc[0]] + repl + src[loc[1]:]
}

// parentURLOf returns the normalized parent URL of rawURL without calling KIO.
func parentURLOf(rawURL string) string {
	u, err := url.Parse(bridge.NormalizeLocationURL(rawURL))
	if err != nil || u.Scheme == "" {
		return ""
	}
	if u.Path == "" || u.Path == "/" {
		return ""
	}
	parent := path.Dir(strings.TrimRight(u.Path, "/"))
	if parent == "." {
		parent = "/"
	}
	u.Path = parent
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return bridge.FormatURL(u)
}

// renameStep is one ordered atomic rename operation (fromURL -> newName in same parent).
type renameStep struct {
	fromURL string
	dstURL  string
	newName string
	staging bool
}

// buildRenameSteps orders a validated batch rename plan so:
//   - deeper paths run before parent folders (in case both a folder and its children are selected)
//   - chained renames (a->b, b->c) execute without colliding
//   - swap cycles (a->b, b->a) stage through a temporary name in the same directory
func buildRenameSteps(plan BatchRenamePlan) []renameStep {
	type pendingMove struct {
		srcURL    string
		dstURL    string
		parentURL string
		newName   string
		depth     int
	}

	var pending []pendingMove
	for _, e := range plan.Entries {
		if !e.Changed || e.Error != "" {
			continue
		}
		srcURL := bridge.NormalizeLocationURL(e.Item.URL)
		parent := bridge.NormalizeLocationURL(e.Item.ParentURL)
		if parent == "" {
			parent = parentURLOf(srcURL)
		}
		if parent == "" {
			continue
		}
		dstURL := bridge.NormalizeLocationURL(JoinChildURL(parent, e.NewName))
		if dstURL == srcURL {
			continue
		}
		pending = append(pending, pendingMove{
			srcURL:    srcURL,
			dstURL:    dstURL,
			parentURL: parent,
			newName:   e.NewName,
			depth:     strings.Count(srcURL, "/"),
		})
	}
	if len(pending) == 0 {
		return nil
	}

	// Process deeper paths first so child items inside renamed folders move first.
	slices.SortStableFunc(pending, func(a, b pendingMove) int {
		if a.depth != b.depth {
			return b.depth - a.depth
		}
		return 0
	})

	hasPendingDescendant := func(srcURL string, list []pendingMove) bool {
		prefix := srcURL + "/"
		for _, other := range list {
			if strings.HasPrefix(other.srcURL, prefix) {
				return true
			}
		}
		return false
	}

	steps := make([]renameStep, 0, len(pending)+2)
	occupied := make(map[string]bool, len(pending))
	for _, m := range pending {
		occupied[m.srcURL] = true
	}
	tmpSeq := 0

	for len(pending) > 0 {
		progressed := false
		// Move every item whose destination is unoccupied and whose descendants
		// have already finished moving (so parent folders never rename before
		// chained/cycled children inside them).
		next := make([]pendingMove, 0, len(pending))
		for _, m := range pending {
			if !occupied[m.dstURL] && !hasPendingDescendant(m.srcURL, pending) {
				steps = append(steps, renameStep{fromURL: m.srcURL, dstURL: m.dstURL, newName: m.newName})
				delete(occupied, m.srcURL)
				occupied[m.dstURL] = true
				progressed = true
			} else {
				next = append(next, m)
			}
		}
		pending = next
		if progressed || len(pending) == 0 {
			continue
		}

		// Remaining entries form a cycle (e.g. a -> b, b -> a): stage the deepest
		// pending entry (pending[0], guaranteed to have no pending descendants)
		// to a short unique temp name in the same directory.
		m := &pending[0]
		var tmpName, tmpURL string
		for {
			tmpSeq++
			tmpName = fmt.Sprintf(".scout-batch-rename-%d", tmpSeq)
			tmpURL = bridge.NormalizeLocationURL(JoinChildURL(m.parentURL, tmpName))
			if occupied[tmpURL] {
				continue
			}
			lp, ok := bridge.LocalPath(tmpURL)
			if !ok {
				break
			}
			_, err := os.Lstat(lp)
			if err != nil {
				// Free (ENOENT) or unreadable directory — never spin infinitely.
				break
			}
		}
		steps = append(steps, renameStep{fromURL: m.srcURL, dstURL: tmpURL, newName: tmpName, staging: true})
		delete(occupied, m.srcURL)
		m.srcURL = tmpURL
		occupied[tmpURL] = true
	}

	return steps
}

// BatchRename executes all valid changes in plan sequentially via KIO::moveAs
// (recording each rename in FileUndoManager) and calls onDone once all steps complete.
func BatchRename(plan BatchRenamePlan, parentWindow unsafe.Pointer, onDone func(renamed int, errMsg string)) {
	steps := buildRenameSteps(plan)
	if len(steps) == 0 {
		if onDone != nil {
			onDone(0, "")
		}
		return
	}

	failed := make(map[string]bool)
	var runStep func(idx int, succeeded int, firstErr string)
	runStep = func(idx int, succeeded int, firstErr string) {
		for idx < len(steps) {
			st := steps[idx]
			// Skip any step whose source failed to be staged/created or whose
			// destination is still occupied by an earlier failed move.
			if failed[st.fromURL] || failed[st.dstURL] {
				failed[st.fromURL] = true
				idx++
				continue
			}
			renameURL(st.fromURL, st.newName, parentWindow, func(_ string, errMsg string) {
				if errMsg != "" {
					if firstErr == "" {
						firstErr = errMsg
					}
					failed[st.fromURL] = true
					failed[st.dstURL] = true
					if st.staging {
						if onDone != nil {
							onDone(succeeded, firstErr)
						}
						return
					}
				} else if !st.staging {
					succeeded++
				}
				runStep(idx+1, succeeded, firstErr)
			})
			return
		}
		if onDone != nil {
			onDone(succeeded, firstErr)
		}
	}
	runStep(0, 0, "")
}
