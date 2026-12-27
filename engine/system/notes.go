package system

import (
	"fmt"
	"strings"
)

// ReleaseNotes holds structured, categorized release metadata extracted from the changelog
// and cryptographically bound inside a paired release manifest.
type ReleaseNotes struct {
	Title        string   `json:"title,omitempty"`
	Version      string   `json:"version"`
	Date         string   `json:"date,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	Improvements []string `json:"improvements,omitempty"`
	Security     []string `json:"security,omitempty"`
	Fixes        []string `json:"fixes,omitempty"`
	UpgradeNotes []string `json:"upgrade_notes,omitempty"`
	RawMarkdown  string   `json:"-"`
}

func normalizeVersionTag(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

// ExtractReleaseNotes extracts and parses one structured release section from changelog markdown.
// Returns an error when the requested version section is missing or empty.
func ExtractReleaseNotes(changelog, version string) (ReleaseNotes, error) {
	want := normalizeVersionTag(version)
	if want == "" {
		return ReleaseNotes{}, fmt.Errorf("release version is required")
	}
	lines := strings.Split(strings.ReplaceAll(changelog, "\r\n", "\n"), "\n")
	start := -1
	end := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if !strings.HasPrefix(trim, "## ") {
			continue
		}
		heading := strings.TrimSpace(strings.TrimPrefix(trim, "## "))
		tok := strings.Fields(heading)
		if len(tok) == 0 {
			continue
		}
		if normalizeVersionTag(tok[0]) == want {
			start = i
			continue
		}
		if start >= 0 {
			end = i
			break
		}
	}
	if start < 0 {
		return ReleaseNotes{}, fmt.Errorf("changelog section missing for release %s", version)
	}
	secLines := lines[start:end]
	raw := strings.TrimSpace(strings.Join(secLines, "\n"))
	if raw == "" {
		return ReleaseNotes{}, fmt.Errorf("changelog section empty for release %s", version)
	}

	notes := ReleaseNotes{
		Version:     strings.TrimSpace(version),
		Title:       strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(secLines[0]), "## ")),
		RawMarkdown: raw,
	}

	section := ""
	for _, line := range secLines[1:] {
		trim := strings.TrimSpace(line)
		if trim == "" {
			continue
		}
		if strings.HasPrefix(trim, "### ") {
			section = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(trim, "### ")))
			continue
		}
		low := strings.ToLower(trim)
		if section == "" {
			if strings.HasPrefix(low, "release date:") {
				notes.Date = strings.TrimSpace(trim[len("Release Date:"):])
				continue
			}
			if strings.HasPrefix(low, "protocol compatibility:") {
				notes.Protocol = strings.TrimSpace(trim[len("Protocol Compatibility:"):])
				continue
			}
		}
		if strings.HasPrefix(trim, "- ") || strings.HasPrefix(trim, "* ") {
			item := strings.TrimSpace(trim[2:])
			if item == "" {
				continue
			}
			switch {
			case strings.Contains(section, "capabilit"):
				notes.Capabilities = append(notes.Capabilities, item)
			case strings.Contains(section, "improvement") || strings.Contains(section, "optimiz"):
				notes.Improvements = append(notes.Improvements, item)
			case strings.Contains(section, "security"):
				notes.Security = append(notes.Security, item)
			case strings.Contains(section, "fix"):
				notes.Fixes = append(notes.Fixes, item)
			case strings.Contains(section, "schema") || strings.Contains(section, "migration") || strings.Contains(section, "upgrade"):
				notes.UpgradeNotes = append(notes.UpgradeNotes, item)
			}
		}
	}
	return notes, nil
}
