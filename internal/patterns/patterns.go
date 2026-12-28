// Package patterns finds the design and architecture patterns a PHP project's own code builds (Repository, Strategy,
// Decorator, CQRS, Hexagonal Architecture …), by reading its classes' declarations: names, namespaces, parents,
// interfaces, attributes, constructors and methods. Only what the project writes itself counts, never what its
// framework brings; each finding names how many classes show it and some of their files, so a person can check it.
// No AI and nothing leaves the computer here.
package patterns

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/profilement-app/cli/internal/gitignore"
)

// Finding is a pattern the code shows.
type Finding struct {
	// Name is the pattern's name as the catalog writes it ("Repository pattern").
	Name string
	// Count is the number of classes (or files) that show it.
	Count int
	// Files are some of those files, relative to the project's folder.
	Files []string
	// Evidence says it in a line ("4 classes, e.g. src/Order/OrderRepository.php").
	Evidence string
}

const (
	// maxFiles and maxFileSize keep a huge folder from taking long.
	maxFiles    = 20000
	maxFileSize = 512 * 1024
	maxExamples = 3
)

// skippedDirs hold no code of the project's own: dependencies, build output, caches, and tests.
var skippedDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true, "target": true, ".idea": true,
	".vscode": true, ".cache": true, "var": true, "tmp": true, "coverage": true, "storage": true, "public": true,
	"tests": true, "Tests": true, "test": true, "Test": true, "fixtures": true, "Fixtures": true, "_laravel_idea": true,
	"cache": true, "generated": true,
}

// Folder reads the PHP files below root and returns the patterns found, sorted by name.
func Folder(root string) ([]Finding, error) {
	var classes []phpClass
	var configs []configFile
	var paths []string
	files := 0

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if entry.IsDir() {
			if path != root && (skippedDirs[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}

			return nil
		}

		name := entry.Name()

		switch {
		case strings.HasSuffix(name, ".php") && !strings.HasSuffix(name, "Test.php") && !strings.HasSuffix(name, ".blade.php"):
			if files >= maxFiles {
				return nil
			}

			files++
			paths = append(paths, path)
		case strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".xml"):
			paths = append(paths, path)
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	for _, path := range gitignore.Without(root, paths) {
		source, ok := readSmall(path)

		if !ok {
			continue
		}

		relative, _ := filepath.Rel(root, path)
		relative = filepath.ToSlash(relative)

		if strings.HasSuffix(path, ".php") {
			classes = append(classes, parseFile(source, relative)...)
		} else {
			configs = append(configs, configFile{relative, source})
		}
	}

	return Find(classes, configs), nil
}

func readSmall(path string) (string, bool) {
	info, err := os.Stat(path)

	if err != nil || info.Size() > maxFileSize {
		return "", false
	}

	content, err := os.ReadFile(path)

	if err != nil {
		return "", false
	}

	return string(content), true
}

// configFile is a YAML or XML file of the project (Symfony's configuration, a service definition).
type configFile struct {
	File   string
	Source string
}

// model is the project's code as the rules see it.
type model struct {
	classes []*phpClass
	byFQN   map[string]*phpClass
	// children are the project's own classes per parent class or interface (also a framework's).
	children map[string][]*phpClass
	configs  []configFile
}

// Find runs the rules over the classes and configuration files.
func Find(parsed []phpClass, configs []configFile) []Finding {
	code := &model{byFQN: map[string]*phpClass{}, children: map[string][]*phpClass{}, configs: configs}

	for index := range parsed {
		class := &parsed[index]
		code.classes = append(code.classes, class)
		code.byFQN[strings.ToLower(class.FQN)] = class

		for _, parent := range append(append([]string{}, class.Extends...), class.Implements...) {
			key := strings.ToLower(parent)
			code.children[key] = append(code.children[key], class)
		}
	}

	var findings []Finding

	for _, rule := range rules {
		matched := rule.match(code)
		files := fileList(matched)

		if len(matched) < rule.least || len(files) == 0 {
			continue
		}

		finding := Finding{Name: rule.name, Count: len(matched), Files: files}
		finding.Evidence = fmt.Sprintf("%s, e.g. %s", counted(matched, rule.unit), strings.Join(files, ", "))
		findings = append(findings, finding)
	}

	sort.Slice(findings, func(a, b int) bool { return findings[a].Name < findings[b].Name })

	return findings
}

// counted says how many classes (or the rule's unit) and configuration files show a pattern: "3 classes and 1 file".
func counted(matched []*phpClass, unit string) string {
	classes, configs := 0, 0

	for _, class := range matched {
		if class.Kind == "config" {
			configs++
		} else {
			classes++
		}
	}

	if unit == "" {
		unit = "class"
	}

	var parts []string

	if classes > 0 {
		parts = append(parts, plural(classes, unit))
	}

	if configs > 0 {
		parts = append(parts, plural(configs, "file"))
	}

	return strings.Join(parts, " and ")
}

func plural(count int, unit string) string {
	switch {
	case count == 1:
		return "1 " + unit
	case strings.HasSuffix(unit, "s"):
		return fmt.Sprintf("%d %ses", count, unit)
	default:
		return fmt.Sprintf("%d %ss", count, unit)
	}
}

// fileList is up to maxExamples of the classes' files, each once, in a stable order.
func fileList(classes []*phpClass) []string {
	seen := map[string]bool{}
	var files []string

	for _, class := range classes {
		if !seen[class.File] {
			seen[class.File] = true
			files = append(files, class.File)
		}
	}

	sort.Strings(files)

	if len(files) > maxExamples {
		files = files[:maxExamples]
	}

	return files
}

// own reports whether a name is one of the project's classes or interfaces.
func (code *model) own(fqn string) *phpClass {
	return code.byFQN[strings.ToLower(fqn)]
}

// isA reports whether a class extends or implements one of the names (fully qualified, any case), also through its
// own parents.
func (code *model) isA(class *phpClass, names ...string) bool {
	seen := map[*phpClass]bool{}

	var walk func(*phpClass) bool
	walk = func(current *phpClass) bool {
		if current == nil || seen[current] {
			return false
		}

		seen[current] = true

		for _, parent := range append(append([]string{}, current.Extends...), current.Implements...) {
			for _, name := range names {
				if strings.EqualFold(parent, name) {
					return true
				}
			}

			if walk(code.own(parent)) {
				return true
			}
		}

		return false
	}

	return walk(class)
}

// selectClasses is the classes of the project for which keep is true.
func (code *model) selectClasses(keep func(*phpClass) bool) []*phpClass {
	var result []*phpClass

	for _, class := range code.classes {
		if keep(class) {
			result = append(result, class)
		}
	}

	return result
}

func (class *phpClass) method(name string) *phpMethod {
	for index := range class.Methods {
		if strings.EqualFold(class.Methods[index].Name, name) {
			return &class.Methods[index]
		}
	}

	return nil
}

func (class *phpClass) hasMethodPrefix(prefixes ...string) bool {
	for _, method := range class.Methods {
		lower := strings.ToLower(method.Name)

		for _, prefix := range prefixes {
			if strings.HasPrefix(lower, prefix) {
				return true
			}
		}
	}

	return false
}

func (class *phpClass) hasAttribute(names ...string) bool {
	for _, attribute := range append(append([]string{}, class.Attributes...), class.BodyAttributes...) {
		for _, name := range names {
			if strings.EqualFold(attribute, name) || strings.EqualFold(lastPart(attribute), name) {
				return true
			}
		}
	}

	return false
}

// inSegment reports whether a namespace has one of the segments (any case: "ValueObject", "Dto").
func (class *phpClass) inSegment(segments ...string) bool {
	for _, part := range strings.Split(class.Namespace, "\\") {
		for _, segment := range segments {
			if strings.EqualFold(part, segment) {
				return true
			}
		}
	}

	return false
}

func (class *phpClass) isClass() bool {
	return class.Kind == "class"
}

func hasSuffixFold(name string, suffixes ...string) bool {
	lower := strings.ToLower(name)

	for _, suffix := range suffixes {
		if strings.HasSuffix(lower, strings.ToLower(suffix)) {
			return true
		}
	}

	return false
}

func hasPrefixFold(name string, prefixes ...string) bool {
	lower := strings.ToLower(name)

	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, strings.ToLower(prefix)) {
			return true
		}
	}

	return false
}

func containsFold(name string, parts ...string) bool {
	lower := strings.ToLower(name)

	for _, part := range parts {
		if strings.Contains(lower, strings.ToLower(part)) {
			return true
		}
	}

	return false
}

func containsType(types []string, name string) bool {
	for _, typeName := range types {
		if strings.EqualFold(typeName, name) {
			return true
		}
	}

	return false
}
