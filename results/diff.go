package results

import (
	"fmt"
	"strings"
)

// FormatDiff formats a raw diff into a cleaner presentation.
func FormatDiff(rawDiff string) string {
	if rawDiff == "" {
		return "No changes detected."
	}
	return rawDiff
}

// SummarizeChanges creates a human-readable summary of file changes.
func SummarizeChanges(added, modified, deleted []string) string {
	var parts []string

	if len(added) > 0 {
		parts = append(parts, fmt.Sprintf("Created %d file(s): %s", len(added), strings.Join(added, ", ")))
	}
	if len(modified) > 0 {
		parts = append(parts, fmt.Sprintf("Modified %d file(s): %s", len(modified), strings.Join(modified, ", ")))
	}
	if len(deleted) > 0 {
		parts = append(parts, fmt.Sprintf("Deleted %d file(s): %s", len(deleted), strings.Join(deleted, ", ")))
	}

	if len(parts) == 0 {
		return "No file changes detected."
	}

	return strings.Join(parts, "\n")
}

// DiffStats parses a unified diff and returns basic statistics.
type DiffStats struct {
	FilesChanged int
	Insertions   int
	Deletions    int
}

// ParseDiffStats extracts basic stats from a unified diff.
func ParseDiffStats(diff string) DiffStats {
	stats := DiffStats{}
	lines := strings.Split(diff, "\n")

	for _, line := range lines {
		if strings.HasPrefix(line, "diff --git") {
			stats.FilesChanged++
		} else if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") {
			stats.Insertions++
		} else if strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---") {
			stats.Deletions++
		}
	}

	return stats
}

// FormatStats formats diff stats as a string.
func (s DiffStats) String() string {
	return fmt.Sprintf("%d file(s) changed, %d insertions(+), %d deletions(-)",
		s.FilesChanged, s.Insertions, s.Deletions)
}
