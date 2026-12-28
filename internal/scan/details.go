package scan

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/profilement-app/cli/internal/describe"
)

// ecosystems are the package systems by the name of their manifest.
var ecosystems = map[string]string{
	"composer.json": "composer", "package.json": "npm", "go.mod": "go", "pyproject.toml": "pip", "gemfile": "rubygems",
	"pom.xml": "maven", "build.gradle": "gradle", "build.gradle.kts": "gradle", "cargo.toml": "cargo",
}

// ecosystemOf is the package system a manifest belongs to, empty for other files.
func ecosystemOf(lower string) string {
	switch {
	case ecosystems[lower] != "":
		return ecosystems[lower]
	case strings.HasPrefix(lower, "requirements") && strings.HasSuffix(lower, ".txt"):
		return "pip"
	case strings.HasSuffix(lower, ".csproj"):
		return "nuget"
	}

	return ""
}

// containerFile says a file configures containers: a Dockerfile, a Compose file, DDEV's or Anodosys's configuration.
func containerFile(relative, lower string) bool {
	return lower == "dockerfile" || strings.HasPrefix(lower, "dockerfile.") || strings.HasSuffix(lower, ".dockerfile") ||
		isComposeFile(lower) || isDDEVConfig(relative) || lower == "ads.json"
}

// annotated adds to the terms one file or folder gave what a suggestion tells about them: their ecosystem, how they
// were found and the line naming them. A reader's own values are kept.
func annotated(root string, terms []Term) []Term {
	// linesOf are the lines of each file read, by its relative path (a package imported by the code has its own file).
	linesOf := map[string][]string{}

	for index := range terms {
		term := &terms[index]
		lower := strings.ToLower(filepath.Base(term.File))
		ecosystem := ecosystemOf(lower)

		if term.FoundBy == "" {
			term.FoundBy = foundBy(*term, lower, ecosystem)
		}

		if term.Ecosystem == "" {
			switch {
			case ecosystem != "":
				term.Ecosystem = ecosystem
			case term.FoundBy == "container-image":
				term.Ecosystem = "docker-image"
			case term.FoundBy == "cdn" && term.Package != "":
				term.Ecosystem = "npm"
			case term.FoundBy == "import" && term.Package != "":
				term.Ecosystem = "composer"
			}
		}

		if term.Quote != "" || strings.HasPrefix(term.File, "*") {
			continue
		}

		if term.Evidence != "" {
			term.Quote = term.Evidence

			continue
		}

		lines, ok := linesOf[term.File]

		if !ok {
			if path := filepath.Join(root, term.File); fileExists(path) {
				lines = strings.Split(readFile(path), "\n")
			}

			linesOf[term.File] = lines
		}

		term.Quote = quoteOf(lines, *term)
	}

	return terms
}

// foundBy says how a term was found, by its file.
func foundBy(term Term, lower, ecosystem string) string {
	switch {
	case term.Evidence != "":
		return "code-pattern"
	case strings.HasPrefix(term.File, "*"):
		return "file-type"
	case isTemplate(lower):
		return "cdn"
	case containerFile(term.File, lower) && term.Package != "":
		return "container-image"
	case isShellScript(lower) || lower == "justfile" || lower == ".justfile" || lower == "makefile":
		return "command"
	case ecosystem != "" && term.Package != "":
		return "dependency"
	case ecosystem != "":
		return "manifest"
	case term.Package != "":
		// A package the project's own code imports (composer's indirect packages): its file is the importing one.
		return "import"
	}

	return "config-file"
}

// quoteOf is the line naming the term, trimmed: the first one with its package in quotes (a manifest's dependency
// line rather than a script calling it), else with its package, else with its name as a whole word. Comments and
// lines that look secret are never quoted.
func quoteOf(lines []string, term Term) string {
	var patterns []*regexp.Regexp

	if pkg := regexp.QuoteMeta(strings.ToLower(term.Package)); pkg != "" {
		patterns = append(patterns, regexp.MustCompile(`["']`+pkg+`["']`), regexp.MustCompile(pkg))
	} else if name := regexp.QuoteMeta(strings.ToLower(term.Name)); len(name) >= 2 {
		patterns = append(patterns, regexp.MustCompile(`(^|[^a-z0-9_])`+name+`([^a-z0-9_]|$)`))
	}

	for _, pattern := range patterns {
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)

			if pattern.MatchString(strings.ToLower(trimmed)) && !comment(trimmed) && !describe.LooksSecret(trimmed) {
				return trimmed
			}
		}
	}

	return ""
}

// comment says a line is a comment in a shell script, Dockerfile, PHP, JavaScript, YAML or TOML file.
func comment(line string) bool {
	for _, start := range []string{"#", "//", "/*", "*", "--", ";"} {
		if strings.HasPrefix(line, start) {
			return true
		}
	}

	return false
}

// details are what a package says about itself.
type details struct {
	description, url string
}

// withDetails adds to terms found by a package that package's description and homepage.
func withDetails(terms []Term, of func(pkg string) details) []Term {
	for index := range terms {
		if terms[index].Package == "" {
			continue
		}

		found := of(terms[index].Package)

		if terms[index].Description == "" {
			terms[index].Description = found.description
		}

		if terms[index].URL == "" {
			terms[index].URL = found.url
		}
	}

	return terms
}

// composerDetails are the description and homepage (else public source repository) composer.lock gives per package.
func composerDetails(path string) func(string) details {
	var lock struct {
		Packages    []composerDescribed `json:"packages"`
		PackagesDev []composerDescribed `json:"packages-dev"`
	}

	byName := map[string]details{}

	if json.Unmarshal([]byte(readFile(sibling(path, "composer.lock"))), &lock) == nil {
		for _, item := range append(lock.Packages, lock.PackagesDev...) {
			link := webURL(item.Homepage)

			if link == "" && !privatePackage(item.Source.URL) {
				link = webURL(item.Source.URL)
			}

			byName[strings.ToLower(item.Name)] = details{oneLine(item.Description), link}
		}
	}

	return func(pkg string) details { return byName[pkg] }
}

// composerDescribed is what composer.lock says about a package beside its version.
type composerDescribed struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Homepage    string `json:"homepage"`
	Source      struct {
		URL string `json:"url"`
	} `json:"source"`
}

// npmDetails are the description and homepage (else repository) of a package installed in node_modules beside
// package.json; nothing when it is not installed.
func npmDetails(path string) func(string) details {
	folder := filepath.Join(filepath.Dir(path), "node_modules")

	return func(pkg string) details {
		var manifest struct {
			Description string          `json:"description"`
			Homepage    string          `json:"homepage"`
			Repository  json.RawMessage `json:"repository"`
		}

		// A package name never leaves node_modules ("@scope/name" at most).
		if strings.Contains(pkg, "..") || strings.Count(pkg, "/") > 1 {
			return details{}
		}

		content, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(pkg), "package.json"))

		if err != nil || json.Unmarshal(content, &manifest) != nil {
			return details{}
		}

		link := webURL(manifest.Homepage)

		if link == "" {
			var repository struct {
				URL string `json:"url"`
			}

			var plain string

			if json.Unmarshal(manifest.Repository, &plain) == nil {
				repository.URL = plain
			} else {
				_ = json.Unmarshal(manifest.Repository, &repository)
			}

			link = webURL(repository.URL)
		}

		return details{oneLine(manifest.Description), link}
	}
}

// webURL is a link people can open: http or https, without credentials and without git's "git+" and ".git"; empty
// for anything else (an SSH address, a shorthand like "github:user/repo").
func webURL(raw string) string {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "git+")
	parsed, err := url.Parse(raw)

	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return ""
	}

	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.Path = strings.TrimSuffix(parsed.Path, ".git")

	return parsed.String()
}

// oneLine is a description on one line, without a secret-looking one.
func oneLine(text string) string {
	text = strings.Join(strings.Fields(text), " ")

	if describe.LooksSecret(text) {
		return ""
	}

	return text
}
