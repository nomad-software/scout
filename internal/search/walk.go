package search

import (
	"cmp"
	"context"
	"io/fs"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/nomad-software/scout/internal/config"
)

// DefaultMaxResults caps the number of ranked results kept per recursive search.
const DefaultMaxResults = 1000

const streamInterval = 60 * time.Millisecond

// Result describes one file or directory matched by a recursive search.
type Result struct {
	Name    string
	RelDir  string
	RelPath string
	AbsPath string
	URL     string
	IsDir   bool
	Hidden  bool
	Size    uint64
	ModTime time.Time
	Score   int
	Depth   int
}

// Options configures a recursive filesystem search.
type Options struct {
	RootDir    string
	Query      string
	ShowHidden bool
	MaxDepth   int
	MaxResults int
}

// Progress reports streamed or final ranked search results.
type Progress struct {
	Results   []Result
	TotalHits int
	Truncated bool
	Done      bool
}

// Walk recursively searches opts.RootDir up to opts.MaxDepth levels deep using
// case-insensitive substring matching. Intermediate batches are delivered via
// onUpdate (if non-nil), and a final Progress{Done: true} is delivered and
// returned unless ctx is cancelled.
func Walk(ctx context.Context, opts Options, onUpdate func(Progress)) Progress {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return Progress{Done: false}
	}
	query := PrepareQuery(opts.Query)
	if opts.RootDir == "" || query == "" {
		p := Progress{Done: true}
		if onUpdate != nil {
			onUpdate(p)
		}
		return p
	}

	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = config.DefaultSearchDepth
	}
	maxResults := opts.MaxResults
	if maxResults <= 0 {
		maxResults = DefaultMaxResults
	}

	rootClean, absErr := filepath.Abs(opts.RootDir)
	if absErr != nil {
		rootClean = filepath.Clean(opts.RootDir)
	}
	var results []Result
	totalHits := 0
	dirty := false
	lastEmit := time.Now()
	visited := 0

	emit := func(done bool) Progress {
		sortResults(results)
		if len(results) > maxResults {
			results = results[:maxResults]
		}
		snap := make([]Result, len(results))
		copy(snap, results)
		p := Progress{
			Results:   snap,
			TotalHits: totalHits,
			Truncated: totalHits > maxResults,
			Done:      done,
		}
		if onUpdate != nil && ctx.Err() == nil {
			onUpdate(p)
		}
		dirty = false
		lastEmit = time.Now()
		return p
	}

	_ = filepath.WalkDir(rootClean, func(curPath string, d fs.DirEntry, err error) error {
		visited++
		if visited&31 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if curPath == rootClean {
			return nil
		}

		relOS, err := filepath.Rel(rootClean, curPath)
		if err != nil || relOS == "." || relOS == "" {
			return nil
		}
		relSlash := filepath.ToSlash(relOS)
		depth := 1 + strings.Count(relSlash, "/")
		if depth > maxDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		name := d.Name()
		isDot := strings.HasPrefix(name, ".")
		if !opts.ShowHidden && isDot {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if score, ok := MatchNormalized(query, name, relSlash); ok {
			info, infoErr := d.Info()
			if infoErr == nil {
				relDir := path.Dir(relSlash)
				if relDir == "." {
					relDir = ""
				}
				var size uint64
				if !info.IsDir() && info.Size() > 0 {
					size = uint64(info.Size())
				}
				results = append(results, Result{
					Name:    name,
					RelDir:  relDir,
					RelPath: relSlash,
					AbsPath: curPath,
					URL:     fileURL(curPath),
					IsDir:   info.IsDir(),
					Hidden:  hasHiddenComponent(relSlash),
					Size:    size,
					ModTime: info.ModTime(),
					Score:   score,
					Depth:   depth,
				})
				totalHits++
				dirty = true

				// Periodically prune surplus low-scoring matches so memory stays bounded.
				if len(results) >= maxResults*2 {
					sortResults(results)
					results = results[:maxResults]
				}
			}
		}

		if dirty && onUpdate != nil && time.Since(lastEmit) >= streamInterval {
			emit(false)
		}

		// Stop descending once we reach MaxDepth (the directory itself was already matched above).
		if d.IsDir() && depth >= maxDepth {
			return filepath.SkipDir
		}
		return nil
	})

	if ctx.Err() != nil {
		return Progress{Done: false}
	}
	return emit(true)
}

func sortResults(results []Result) {
	slices.SortStableFunc(results, func(a, b Result) int {
		if c := cmp.Compare(b.Score, a.Score); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Depth, b.Depth); c != 0 {
			return c
		}
		if c := cmp.Compare(len(a.Name), len(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.RelPath), strings.ToLower(b.RelPath))
	})
}

func hasHiddenComponent(relSlash string) bool {
	for _, part := range strings.Split(relSlash, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

func fileURL(absPath string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Clean(absPath))}).String()
}
