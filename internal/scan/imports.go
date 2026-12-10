package scan

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// maxImportFiles and maxImportFileSize keep a huge code base from taking long.
	maxImportFiles    = 20000
	maxImportFileSize = 512 * 1024
)

// useStatement is a PHP import ("use GuzzleHttp\Exception\RequestException;", "use Monolog\{Logger, Level};").
var useStatement = regexp.MustCompile(`(?m)^[ \t]*use[ \t]+(?:function[ \t]+|const[ \t]+)?\\?([A-Za-z_][A-Za-z0-9_]*(?:\\[A-Za-z0-9_]+)*\\?)`)

// importedBy says which file imports a namespace first, and whether any of the project's own (not its tests') code
// does.
type importedBy struct {
	file string
	main bool
}

// autoloadDirs are the folders (and files) of an autoload section of composer.json: its psr-4, psr-0 and classmap.
func autoloadDirs(section json.RawMessage) []string {
	var autoload struct {
		PSR4     map[string]json.RawMessage `json:"psr-4"`
		PSR0     map[string]json.RawMessage `json:"psr-0"`
		Classmap []string                   `json:"classmap"`
	}

	if len(section) == 0 || json.Unmarshal(section, &autoload) != nil {
		return nil
	}

	var dirs []string

	for _, paths := range []map[string]json.RawMessage{autoload.PSR4, autoload.PSR0} {
		for _, namespace := range sortedKeys(paths) {
			var one string
			var many []string

			if json.Unmarshal(paths[namespace], &one) == nil {
				dirs = append(dirs, one)
			} else if json.Unmarshal(paths[namespace], &many) == nil {
				dirs = append(dirs, many...)
			}
		}
	}

	return append(dirs, autoload.Classmap...)
}

// autoloadNamespaces are the namespaces a locked package's psr-4 and psr-0 autoloading declares ("GuzzleHttp\").
func autoloadNamespaces(section json.RawMessage) []string {
	var autoload struct {
		PSR4 map[string]json.RawMessage `json:"psr-4"`
		PSR0 map[string]json.RawMessage `json:"psr-0"`
	}

	if len(section) == 0 || json.Unmarshal(section, &autoload) != nil {
		return nil
	}

	var namespaces []string

	for _, declared := range []map[string]json.RawMessage{autoload.PSR4, autoload.PSR0} {
		for _, namespace := range sortedKeys(declared) {
			if strings.HasSuffix(namespace, `\`) && len(namespace) > 1 {
				namespaces = append(namespaces, namespace)
			}
		}
	}

	return namespaces
}

// phpImports are the namespaces the PHP files of the project's autoload folders import, each with every parent
// ("guzzlehttp\exception\" and "guzzlehttp\"), in lower case. base is composer.json's folder, relativeBase that
// folder relative to the scanned one (for the files named). The dev folders (autoload-dev) are read after the others
// and never inside them, so that tests inside src/ do not count as the project's own code.
func phpImports(base, relativeBase string, mainDirs, devDirs []string) map[string]importedBy {
	imports := map[string]importedBy{}
	files := 0
	devRoots := map[string]bool{}

	for _, dir := range devDirs {
		devRoots[filepath.Clean(filepath.Join(base, dir))] = true
	}

	read := func(dirs []string, main bool) {
		for _, dir := range dirs {
			root := filepath.Clean(filepath.Join(base, dir))

			// Only folders inside the project (no "../vendor-elsewhere").
			if relative, err := filepath.Rel(base, root); err != nil || strings.HasPrefix(relative, "..") {
				continue
			}

			_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}

				if files >= maxImportFiles {
					return filepath.SkipAll
				}

				if entry.IsDir() {
					if path != root && (skippedDirs[entry.Name()] || (main && devRoots[path])) {
						return filepath.SkipDir
					}

					return nil
				}

				if !strings.HasSuffix(strings.ToLower(entry.Name()), ".php") {
					return nil
				}

				if info, err := entry.Info(); err != nil || info.Size() > maxImportFileSize {
					return nil
				}

				files++
				relative, _ := filepath.Rel(base, path)
				named := filepath.ToSlash(filepath.Join(relativeBase, relative))

				for _, match := range useStatement.FindAllStringSubmatch(readFile(path), -1) {
					parts := strings.Split(strings.Trim(strings.ToLower(match[1]), `\`), `\`)

					for length := 1; length <= len(parts); length++ {
						prefix := strings.Join(parts[:length], `\`) + `\`
						known, seen := imports[prefix]

						if !seen {
							imports[prefix] = importedBy{file: named, main: main}
						} else if main && !known.main {
							imports[prefix] = importedBy{file: named, main: true}
						}
					}
				}

				return nil
			})
		}
	}

	read(mainDirs, true)
	read(devDirs, false)

	return imports
}
