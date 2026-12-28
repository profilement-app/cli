// Package describe collects what a project's own texts say it is about: the description of its manifests, the prose of
// its README and, when asked for, its CLAUDE.md and the notes Claude Code keeps on its folder. Profilement looks for kinds of project, roles,
// industries and skills in it; nothing of the code is read. Code blocks, HTML and lines that look like secrets are left
// out, and the text is cut to MaxLength.
package describe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// MaxLength is the longest description sent (the server keeps no more).
const MaxLength = 20000

// maxPart is the most one file gives.
const maxPart = 4000

// Source is one text the description took from.
type Source struct {
	// Name says where it comes from ("README.md", "Claude Code note project-overview.md").
	Name string `json:"name"`
	// Characters is how much of the description it gave.
	Characters int `json:"characters"`
}

// Description is the collected text and where it comes from.
type Description struct {
	Text    string   `json:"text"`
	Sources []Source `json:"sources"`
}

// secret are lines never sent: passwords, tokens, keys, credentials in URLs.
var secret = regexp.MustCompile(`(?i)(password|passwort|passwd|secret|token|api[_-]?key|private[_ -]?key|credential|bearer|-----BEGIN|://[^/\s:@]+:[^@\s]+@|\b[A-Za-z0-9+/_-]{32,}\b)`)

// LooksSecret says a line may hold a password, token, key or credentials, so it is never sent.
func LooksSecret(line string) bool {
	return secret.MatchString(line)
}

// markup is HTML, badges and images.
var markup = regexp.MustCompile(`<[^>]+>|!\[[^\]]*\]\([^)]*\)`)

// Folder collects the description of the project in root; claudeDir is Claude Code's folder, whose notes on the folder
// are added (empty: none — they are working notes, which may hold what is no description: hours, prices, decisions,
// so only when asked for). claudeMD adds CLAUDE.md, whose instructions and internal notes are also no description.
func Folder(root, claudeDir string, claudeMD bool) Description {
	var description Description

	add := func(name, text string) {
		text = clean(text)

		if text == "" {
			return
		}

		separator := ""

		if description.Text != "" {
			separator = "\n\n"
		}

		if text = cut(text, min(maxPart, MaxLength-len(description.Text)-len(separator))); text == "" {
			return
		}

		description.Text += separator + text
		description.Sources = append(description.Sources, Source{Name: name, Characters: len(text)})
	}

	for _, manifest := range []string{"composer.json", "package.json"} {
		add(manifest, manifestDescription(filepath.Join(root, manifest)))
	}

	if readme := readmeOf(root); readme != "" {
		add(filepath.Base(readme), read(readme))
	}

	if claudeMD {
		add("CLAUDE.md", read(filepath.Join(root, "CLAUDE.md")))
	}

	for _, note := range claudeNotes(root, claudeDir) {
		add("Claude Code note "+filepath.Base(note), withoutFrontMatter(read(note)))
	}

	return description
}

// ClaudeDir is Claude Code's folder: $CLAUDE_CONFIG_DIR, else ~/.claude; empty when there is none.
func ClaudeDir() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")

	if dir == "" {
		home, err := os.UserHomeDir()

		if err != nil {
			return ""
		}

		dir = filepath.Join(home, ".claude")
	}

	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}

	return dir
}

// claudeNotes are the memory files Claude Code keeps for the folder (projects/<the path, other characters as "-">/memory).
func claudeNotes(root, claudeDir string) []string {
	if claudeDir == "" {
		return nil
	}

	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(root, "-")
	notes, _ := filepath.Glob(filepath.Join(claudeDir, "projects", slug, "memory", "*.md"))
	sort.Strings(notes)

	return notes
}

// readmeOf is the project's README, empty without one.
func readmeOf(root string) string {
	entries, err := os.ReadDir(root)

	if err != nil {
		return ""
	}

	for _, entry := range entries {
		name := strings.ToLower(entry.Name())

		if !entry.IsDir() && (name == "readme" || name == "readme.md" || name == "readme.txt" || name == "readme.rst") {
			return filepath.Join(root, entry.Name())
		}
	}

	return ""
}

// manifestDescription is the "description" of a composer.json or package.json.
func manifestDescription(path string) string {
	var manifest struct {
		Description string `json:"description"`
	}

	if json.Unmarshal([]byte(read(path)), &manifest) != nil {
		return ""
	}

	return manifest.Description
}

// read is a file's content, empty when it cannot be read or is larger than 1 MB.
func read(path string) string {
	info, err := os.Stat(path)

	if err != nil || info.IsDir() || info.Size() > 1<<20 {
		return ""
	}

	content, err := os.ReadFile(path)

	if err != nil {
		return ""
	}

	return string(content)
}

// withoutFrontMatter drops a leading "---" block (the notes' name and type).
func withoutFrontMatter(text string) string {
	if !strings.HasPrefix(text, "---\n") {
		return text
	}

	if end := strings.Index(text[4:], "\n---"); end >= 0 {
		return text[4+end+4:]
	}

	return text
}

// clean leaves the prose: no code blocks, HTML, badges, secret-looking lines or runs of empty lines.
func clean(text string) string {
	var kept []string
	inCode := false
	empty := 0

	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCode = !inCode

			continue
		}

		if inCode || secret.MatchString(line) {
			continue
		}

		line = strings.TrimRight(markup.ReplaceAllString(line, ""), " \t")

		if strings.TrimSpace(line) == "" {
			if empty++; empty > 1 || len(kept) == 0 {
				continue
			}
		} else {
			empty = 0
		}

		kept = append(kept, line)
	}

	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// cut shortens a text to at most length bytes, at a line's or word's end where possible.
func cut(text string, length int) string {
	if length <= 0 {
		return ""
	}

	if len(text) <= length {
		return text
	}

	text = text[:length]

	// No half character at the end.
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}

	if index := strings.LastIndexAny(text, "\n "); index > length/2 {
		text = text[:index]
	}

	return strings.TrimSpace(text)
}
