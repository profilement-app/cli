package describe

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheProjectsTextsAndClaudeCodesNotesWithoutCodeMarkupOrSecrets(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my.project")
	claude := t.TempDir()
	write(t, filepath.Join(root, "composer.json"), `{"name": "acme/booking", "description": "Books rooms for a library"}`)
	write(t, filepath.Join(root, "README.md"), "# Booking\n\n![build](https://ci.example.org/badge.svg) <img src=\"logo.png\">\nA Laravel API with a Vue front end.\n\n\n\n```bash\nmake install\n```\nThe admin password is hunter2.\nConnect to https://user:pass@example.org/api.\n")
	write(t, filepath.Join(root, "CLAUDE.md"), "Runs in Docker.\n")
	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(root, "-")
	write(t, filepath.Join(claude, "projects", slug, "memory", "b-overview.md"), "---\nname: overview\ntype: project\n---\n\nThe library is open on Sundays.\n")
	write(t, filepath.Join(claude, "projects", slug, "memory", "a-token.md"), "Token: abcdefghijklmnopqrstuvwxyz0123456789ABCD\n")
	write(t, filepath.Join(claude, "projects", "-other-folder", "memory", "x.md"), "Another project.\n")

	description := Folder(root, claude, true)

	want := "Books rooms for a library\n\n# Booking\n\nA Laravel API with a Vue front end.\n\n" +
		"Runs in Docker.\n\nThe library is open on Sundays."

	if description.Text != want {
		t.Errorf("text:\n%s\nwant:\n%s", description.Text, want)
	}

	var names []string

	for _, source := range description.Sources {
		names = append(names, source.Name)
	}

	if got := strings.Join(names, ", "); got != "composer.json, README.md, CLAUDE.md, Claude Code note b-overview.md" {
		t.Errorf("sources: %s", got)
	}
}

func TestCLAUDEmdIsNoDescriptionUnlessAskedFor(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "README.md"), "A booking service.\n")
	write(t, filepath.Join(root, "CLAUDE.md"), "The server's address and the next price talk.\n")

	if description := Folder(root, "", false); description.Text != "A booking service." || len(description.Sources) != 1 {
		t.Errorf("got %+v", description)
	}
}

func TestTheDescriptionIsCutAtAWordWithoutHalfCharacters(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "README.md"), strings.Repeat("Größe ", 2000))

	description := Folder(root, "", false)

	if len(description.Text) > maxPart || !strings.HasSuffix(description.Text, "Größe") {
		t.Errorf("cut to %d bytes, ending %q", len(description.Text), description.Text[len(description.Text)-10:])
	}

	if got := cut("aaaa ü", 6); got != "aaaa" {
		t.Errorf("cut: %q", got)
	}
}

func TestNoFilesNoDescription(t *testing.T) {
	if description := Folder(t.TempDir(), "", false); description.Text != "" || len(description.Sources) != 0 {
		t.Errorf("got %+v", description)
	}
}
