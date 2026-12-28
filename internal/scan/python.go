package scan

import (
	"regexp"
	"strings"
)

// sqliteImport is Python's own SQLite module ("import json, sqlite3", "from sqlite3 import Row"): it is part of the
// language, so no requirements file names it.
var sqliteImport = regexp.MustCompile(`(?m)^[ \t]*(?:import[ \t]+(?:[\w.]+(?:[ \t]+as[ \t]+\w+)?[ \t]*,[ \t]*)*sqlite3\b|from[ \t]+sqlite3(?:\.\w+)*[ \t]+import\b).*`)

// pythonModules are the products a Python file uses through the language's own modules.
func pythonModules(path, relative string) []Term {
	line := sqliteImport.FindString(readFile(path))

	if line == "" {
		return nil
	}

	return []Term{{Name: "SQLite", File: relative, Dev: inHelperFolder(relative), Quote: strings.TrimSpace(line), FoundBy: "import"}}
}
