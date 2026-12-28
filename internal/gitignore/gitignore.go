// Package gitignore tells which files of a folder Git ignores.
package gitignore

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Without leaves out the files Git ignores: code a framework copies into the project (Magento's setup/ and
// pub/, generated proxies) is not the project's own, even outside a vendor folder.
func Without(root string, files []string) []string {
	ignored := Ignored(root, files)

	if len(ignored) == 0 {
		return files
	}

	var kept []string

	for _, file := range files {
		if !ignored[file] {
			kept = append(kept, file)
		}
	}

	return kept
}

// Ignored are the paths (files or folders below root) Git ignores. Each is asked of the repository it lies in, which
// may be a submodule below root; without Git, or outside a repository, none is ignored, nor when root itself is: a
// folder somebody names is meant.
func Ignored(root string, files []string) map[string]bool {
	if len(files) == 0 || exec.Command("git", "-C", root, "check-ignore", "-q", ".").Run() == nil {
		return nil
	}

	groups := map[string][]string{}

	for _, file := range files {
		repository := repositoryOf(root, file)
		groups[repository] = append(groups[repository], file)
	}

	ignored := map[string]bool{}

	for repository, members := range groups {
		for _, file := range gitIgnored(repository, members) {
			ignored[file] = true
		}
	}

	return ignored
}

// repositoryOf is the nearest folder at or above file's that holds a ".git" (a folder, or a submodule's file), not
// above root; root itself otherwise, where Git looks further up.
func repositoryOf(root, file string) string {
	for dir := filepath.Dir(file); strings.HasPrefix(dir, root) && dir != root; dir = filepath.Dir(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
	}

	return root
}

// gitIgnored are the files (absolute, as given) Git ignores in repository. Tracked files never are.
func gitIgnored(repository string, files []string) []string {
	var input bytes.Buffer
	byRelative := map[string]string{}

	for _, file := range files {
		relative, err := filepath.Rel(repository, file)

		if err != nil {
			continue
		}

		relative = filepath.ToSlash(relative)
		byRelative[relative] = file
		input.WriteString(relative)
		input.WriteByte(0)
	}

	command := exec.Command("git", "-C", repository, "check-ignore", "--stdin", "-z")
	command.Stdin = &input
	output, _ := command.Output()
	// Exit status 1 means none is ignored, 128 no repository or another failure: then output is empty.

	var ignored []string

	for _, relative := range strings.Split(string(output), "\x00") {
		if file, ok := byRelative[relative]; ok {
			ignored = append(ignored, file)
		}
	}

	return ignored
}
