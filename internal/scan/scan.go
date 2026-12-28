// Package scan finds what a project uses from the files in its folder: the dependencies its manifests name (with
// the versions its lock files pin), the images its Dockerfiles and Compose files run, the tools its configuration
// files belong to, and its programming languages. No AI and no network: only the files.
package scan

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/profilement-app/cli/internal/gitignore"
)

// Term is one thing the project uses.
type Term struct {
	// Name is the product's name as people write it ("Laravel", "React", "PostgreSQL").
	Name string `json:"name"`
	// Package is the package or image it was found by ("laravel/framework"), empty when found by a file.
	Package string `json:"package,omitempty"`
	// Version is the version the files pin or ask for, empty when none.
	Version string `json:"version,omitempty"`
	// File is the file it was found in, relative to the project's folder.
	File string `json:"file"`
	// Dev is true when only development needs it (require-dev, devDependencies).
	Dev bool `json:"dev"`
	// Kind is empty here (a skill); the API's terms take another kind from --extra.
	Kind string `json:"kind,omitempty"`
	// Evidence says why a term found in the code rather than named by a file applies (a pattern: "4 classes, e.g. …").
	Evidence string `json:"evidence,omitempty"`
	// Guesses are names of the product a plugin, named by its label ("Mollie Payments"), may connect to ("Mollie",
	// "molliepayments"); the catalog decides which one is a product (the command's withGuessedProducts). Not sent.
	Guesses []string `json:"-"`
	// Quote is the line of the file naming the term (a manifest's dependency line), empty when none does or it looks
	// secret. Like the following fields, it is sent only with a suggestion for the company's list of terms.
	Quote string `json:"quote,omitempty"`
	// URL is the package's homepage or repository, when its lock file or installed manifest gives one.
	URL string `json:"url,omitempty"`
	// Description is the package's own one-line description, when its lock file or installed manifest gives one.
	Description string `json:"description,omitempty"`
	// Ecosystem is the package system the file belongs to: composer, npm, pip, cargo, go, maven, gradle, nuget,
	// rubygems or docker-image; empty for other files.
	Ecosystem string `json:"ecosystem,omitempty"`
	// FoundBy says how it was found: dependency, manifest, import, config-file, file-type, command, cdn,
	// container-image or code-pattern.
	FoundBy string `json:"found_by,omitempty"`
}

// skippedDirs are never searched: dependencies, build output, caches.
var skippedDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true, "target": true, ".idea": true,
	".vscode": true, ".cache": true, "var": true, "tmp": true, "coverage": true, "__pycache__": true, ".venv": true,
	"venv": true, ".next": true, ".nuxt": true, "obj": true, ".gradle": true, "storage": true,
}

// dotNetOutput says a "bin" folder is .NET's build output: a project file lies beside it, or it holds Debug or
// Release. Elsewhere bin holds the project's own scripts (bin/deploy.sh, bin/console) and is read.
func dotNetOutput(bin string) bool {
	for _, configuration := range []string{"Debug", "Release"} {
		if info, err := os.Stat(filepath.Join(bin, configuration)); err == nil && info.IsDir() {
			return true
		}
	}

	siblings, _ := os.ReadDir(filepath.Dir(bin))

	for _, sibling := range siblings {
		switch strings.ToLower(filepath.Ext(sibling.Name())) {
		case ".csproj", ".fsproj", ".vbproj", ".sln":
			return true
		}
	}

	return false
}

// maxDepth is how deep below the project's folder manifests are looked for (monorepos keep them in sub-folders).
const maxDepth = 4

// visited is a file or folder the scan came by.
type visited struct {
	path   string
	folder bool
}

// Folder scans a project's folder and returns its terms, each name once (the first file wins, a later one fills a
// missing version; a term is "dev" only when every file says so), sorted by name. What Git ignores (local copies,
// generated reports) is not the project's, except the setup kept out of it on purpose (counts()).
func Folder(root string) ([]Term, error) {
	var entries []visited
	var paths []string

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return nil
		}

		entries = append(entries, visited{path, entry.IsDir()})
		paths = append(paths, path)

		if !entry.IsDir() {
			return nil
		}

		relative, _ := filepath.Rel(root, path)
		depth := strings.Count(relative, string(filepath.Separator))

		if skippedDirs[entry.Name()] || depth >= maxDepth || (entry.Name() == "bin" && dotNetOutput(path)) {
			return filepath.SkipDir
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	ignored := gitignore.Ignored(root, paths)
	var found []Term
	var files []string

	for _, entry := range entries {
		if !counts(entry, ignored) {
			continue
		}

		relative, _ := filepath.Rel(root, entry.path)
		name := filepath.Base(entry.path)

		if entry.folder {
			// A tool's folder counts also when it is not searched (.git).
			found = append(found, annotated(root, byFolder(root, relative, name))...)

			continue
		}

		files = append(files, relative)
		found = append(found, annotated(root, byFile(root, relative, name))...)
	}

	found = append(found, annotated(root, languages(files))...)

	return merge(found), nil
}

// counts says whether an entry is read: what Git doesn't ignore, and of the rest what each developer keeps to
// themselves although the project uses it, in a folder Git doesn't ignore: a tool's own folder (.claude, .ddev), its
// setup (.ddev/config.yaml, ads.json) and WordPress's wp-config.php.
func counts(entry visited, ignored map[string]bool) bool {
	if !ignored[entry.path] {
		return true
	}

	folder, name := filepath.Dir(entry.path), filepath.Base(entry.path)

	if entry.folder {
		return strings.HasPrefix(name, ".") && !ignored[folder]
	}

	if filepath.Base(folder) == ".ddev" {
		return name == "config.yaml" && !ignored[filepath.Dir(folder)]
	}

	return (name == "ads.json" || name == "wp-config.php") && !ignored[folder]
}

// byFile reads the files that name what the project uses.
func byFile(root, relative, name string) []Term {
	path := filepath.Join(root, relative)
	lower := strings.ToLower(name)

	// A web root holds copies of libraries ("public/assets/plugins/lightbox/package.json", its Gruntfile), never the
	// project's own manifests or tool configuration; only its pages' CDN links count.
	if inWebRoot(relative) {
		if isTemplate(lower) {
			return cdnTerms(path, relative)
		}

		return nil
	}

	switch {
	case name == "composer.json":
		return withDetails(composer(path, relative), composerDetails(path))
	case name == "package.json":
		return withDetails(npm(path, relative), npmDetails(path))
	case name == "go.mod":
		return goModules(path, relative)
	case name == "requirements.txt" || (strings.HasPrefix(lower, "requirements") && strings.HasSuffix(lower, ".txt")):
		return pythonRequirements(path, relative)
	case name == "pyproject.toml":
		return pyproject(path, relative)
	case name == "Gemfile":
		return gemfile(path, relative)
	case name == "pom.xml":
		return maven(path, relative)
	case name == "build.gradle" || name == "build.gradle.kts":
		return gradle(path, relative)
	case strings.HasSuffix(lower, ".csproj"):
		return csproj(path, relative)
	case name == "Cargo.toml":
		return cargo(path, relative)
	case lower == "dockerfile" || strings.HasPrefix(lower, "dockerfile.") || strings.HasSuffix(lower, ".dockerfile"):
		return dockerfile(path, relative)
	case isComposeFile(lower):
		return composeFile(path, relative)
	case isDDEVConfig(relative):
		return ddevConfig(path, relative)
	case name == "ads.json":
		return anodosys(path, relative)
	}

	terms := toolsByFile(relative, name)

	switch {
	case lower == "justfile" || lower == ".justfile" || lower == "makefile":
		terms = append(terms, taskRunnerTools(path, relative)...)
		terms = append(terms, scriptTools(path, relative, true)...)
	case isShellScript(lower):
		terms = append(terms, scriptTools(path, relative, false)...)
	case isTemplate(lower):
		terms = append(terms, cdnTerms(path, relative)...)
	case strings.HasSuffix(lower, ".py"):
		terms = append(terms, pythonModules(path, relative)...)
	}

	return terms
}

// webRoots are the folders a web server serves files from.
var webRoots = map[string]bool{"public": true, "htdocs": true, "wwwroot": true, "public_html": true}

// inWebRoot says a file lies in a web root folder, at any depth.
func inWebRoot(relative string) bool {
	parts := strings.Split(filepath.ToSlash(relative), "/")

	for _, part := range parts[:len(parts)-1] {
		if webRoots[strings.ToLower(part)] {
			return true
		}
	}

	return false
}

// fileExists tells whether a path is an existing file.
func fileExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && !info.IsDir()
}

// readFile returns a file's content, empty when it cannot be read or is larger than 5 MB.
func readFile(path string) string {
	info, err := os.Stat(path)

	if err != nil || info.Size() > 5<<20 {
		return ""
	}

	content, err := os.ReadFile(path)

	if err != nil {
		return ""
	}

	return string(content)
}

// merge keeps each name once (case aside), sorted by name; the version is the product's own package's, never an
// add-on's (versionless()).
func merge(terms []Term) []Term {
	byName := map[string]*Term{}
	var order []string

	for _, term := range terms {
		term.Name = strings.TrimSpace(term.Name)

		// An add-on's version, description and homepage are its own, not the product's.
		if versionless(term.Package) {
			term.Version, term.Description, term.URL = "", "", ""
		}

		if term.Name == "" {
			continue
		}

		key := strings.ToLower(term.Name)
		kept, ok := byName[key]

		if !ok {
			copied := term
			byName[key] = &copied
			order = append(order, key)

			continue
		}

		// A missing version is filled, and a release made exact ("6.3" by "6.3.30"; never "6.3" by "6.4").
		if kept.Version == "" || strings.HasPrefix(term.Version, kept.Version+".") {
			kept.Version = term.Version
		}

		if kept.Package == "" {
			kept.Package = term.Package
		}

		// What a package says about itself fits whichever file named it; the quote and how it was found stay the
		// first file's.
		if kept.Description == "" && kept.URL == "" {
			kept.Description, kept.URL = term.Description, term.URL
		}

		kept.Dev = kept.Dev && term.Dev
	}

	result := make([]Term, 0, len(order))

	for _, key := range order {
		result = append(result, *byName[key])
	}

	sort.SliceStable(result, func(i, j int) bool {
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})

	return result
}
