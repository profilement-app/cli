package scan

import (
	"path/filepath"
	"sort"
	"strings"
)

// languageFiles are the endings a language's files have (the longest ending is tried first: ".blade.php").
var languageFiles = map[string]string{
	".php": "PHP", ".blade.php": "Blade", ".twig": "Twig", ".ftl": "FreeMarker", ".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript",
	".jsx": "React", ".ts": "TypeScript", ".tsx": "TypeScript", ".vue": "Vue.js", ".svelte": "Svelte", ".py": "Python",
	".go": "Go", ".rb": "Ruby", ".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin", ".scala": "Scala", ".cs": "C#",
	".fs": "F#", ".vb": "Visual Basic .NET", ".rs": "Rust", ".swift": "Swift", ".m": "Objective-C", ".dart": "Dart",
	".c": "C", ".h": "C", ".cpp": "C++", ".cc": "C++", ".hpp": "C++", ".scss": "Sass", ".sass": "Sass", ".less": "Less",
	".css": "CSS", ".html": "HTML", ".sql": "SQL", ".sh": "Bash", ".ps1": "PowerShell", ".lua": "Lua", ".pl": "Perl",
	".r": "R", ".ex": "Elixir", ".exs": "Elixir", ".erl": "Erlang", ".hs": "Haskell", ".clj": "Clojure", ".groovy": "Groovy",
	".graphql": "GraphQL", ".gql": "GraphQL", ".proto": "Protocol Buffers", ".tf": "Terraform", ".abap": "ABAP",
	".pas": "Delphi", ".dpr": "Delphi", ".dfm": "Delphi", ".xsl": "XSLT", ".xslt": "XSLT", ".md": "",
}

// minFiles is how many files of a language make it count (a stray script is no language of the project).
const minFiles = 3

// languageKey is the ending of a file's name that names its language, "" when none does.
func languageKey(name string) string {
	lower := strings.ToLower(name)

	if strings.HasSuffix(lower, ".blade.php") {
		return ".blade.php"
	}

	if index := strings.LastIndex(lower, "."); index > 0 {
		if _, ok := languageFiles[lower[index:]]; ok {
			return lower[index:]
		}
	}

	return ""
}

// maxHelpers is how many files of a language, nearly all in helper folders, are still only helpers: a project with more
// of them is also written in that language.
const maxHelpers = 9

// helperFolders hold what helps to develop a project rather than the project itself.
var helperFolders = map[string]bool{
	".github": true, ".gitlab": true, "ci": true, "script": true, "scripts": true, "tool": true, "tools": true,
	"test": true, "tests": true,
}

// inHelperFolder says a file lies in a helper folder, at any depth.
func inHelperFolder(relative string) bool {
	parts := strings.Split(filepath.ToSlash(relative), "/")

	for _, part := range parts[:len(parts)-1] {
		if helperFolders[strings.ToLower(part)] {
			return true
		}
	}

	return false
}

// languages are the languages of which the project has at least minFiles files. One with only a few files, nearly all
// in helper folders, is a development term when the project itself is written in another. Bash is not told apart: its
// scripts are helpers wherever they lie.
func languages(files []string) []Term {
	byLanguage, own := map[string]int{}, map[string]int{}
	written := false

	for _, file := range files {
		language := languageFiles[languageKey(filepath.Base(file))]

		if language == "" {
			continue
		}

		byLanguage[language]++

		if !inHelperFolder(file) {
			own[language]++
			written = written || (own[language] >= minFiles && language != "Bash")
		}
	}

	var terms []Term

	for language, count := range byLanguage {
		if count >= minFiles {
			terms = append(terms, Term{
				Name: language, File: "*" + endingsOf(language),
				Dev: written && language != "Bash" && count <= maxHelpers && own[language] < minFiles,
			})
		}
	}

	sort.Slice(terms, func(i, j int) bool { return terms[i].Name < terms[j].Name })

	return terms
}

// endingsOf is the first ending of a language, for the term's file ("*.php").
func endingsOf(language string) string {
	var endings []string

	for ending, name := range languageFiles {
		if name == language {
			endings = append(endings, ending)
		}
	}

	sort.Strings(endings)

	if len(endings) == 0 {
		return ""
	}

	return endings[0]
}
