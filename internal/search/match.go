package search

import "strings"

// PrepareQuery normalizes a search query for case-insensitive substring matching.
func PrepareQuery(query string) string {
	return strings.ToLower(strings.TrimSpace(query))
}

// Match reports whether query is a case-insensitive substring of basename name
// or slash-separated relative path relPath, returning a relevance score (higher
// is better).
func Match(query, name, relPath string) (int, bool) {
	return MatchNormalized(PrepareQuery(query), name, relPath)
}

// MatchNormalized matches a pre-normalized lowercase query against name or relPath.
func MatchNormalized(q, name, relPath string) (int, bool) {
	if q == "" {
		return 0, true
	}
	lowerName := strings.ToLower(name)
	if idx := strings.Index(lowerName, q); idx >= 0 {
		switch {
		case len(q) == len(lowerName):
			return 300, true
		case idx == 0:
			return 200 - min(len(lowerName)/4, 49), true
		default:
			return 140 - min(idx, 40) - min(len(lowerName)/4, 30), true
		}
	}
	if relPath != "" && relPath != name {
		lowerPath := strings.ToLower(relPath)
		if idx := strings.Index(lowerPath, q); idx >= 0 {
			return 60 - min(idx, 30) - min(len(lowerPath)/4, 29), true
		}
	}
	return 0, false
}
