package scan

import (
	"regexp"
	"strings"
)

// ddevDatabases are the products DDEV's database types run.
var ddevDatabases = map[string]string{"mariadb": "MariaDB", "mysql": "MySQL", "postgres": "PostgreSQL"}

// ddevWebservers are the web servers DDEV's webserver types run (both with PHP-FPM).
var ddevWebservers = map[string]string{"nginx-fpm": "nginx", "apache-fpm": "Apache HTTP Server"}

var (
	ddevDatabaseBlock = regexp.MustCompile(`(?m)^database:[ \t]*\n((?:[ \t]+\S.*(?:\n|$))*)`)
	ddevOmitted       = regexp.MustCompile(`(?m)^omit_containers:[ \t]*\[([^\]]*)\]`)
)

// isDDEVConfig is DDEV's project configuration (.ddev/config.yaml, also in a sub-folder of a monorepo).
func isDDEVConfig(relative string) bool {
	slashed := strings.ToLower(strings.ReplaceAll(relative, "\\", "/"))

	return slashed == ".ddev/config.yaml" || strings.HasSuffix(slashed, "/.ddev/config.yaml")
}

// ddevConfig reads what DDEV's configuration runs for development: the PHP and Node.js versions, the web server, the
// database (unless its container is omitted) and Xdebug when it is switched on.
func ddevConfig(path, relative string) []Term {
	content := readFile(path)
	terms := []Term{{Name: "DDEV", File: relative, Dev: true}}

	if version := yamlValue(content, "php_version"); version != "" {
		terms = append(terms, Term{Name: "PHP", Version: versionOf(version), File: relative, Dev: true})
	}

	if version := yamlValue(content, "nodejs_version"); version != "" {
		terms = append(terms, Term{Name: "Node.js", Version: versionOf(version), File: relative, Dev: true})
	}

	if server, ok := ddevWebservers[yamlValue(content, "webserver_type")]; ok {
		terms = append(terms, Term{Name: server, File: relative, Dev: true}, Term{Name: "PHP-FPM", File: relative, Dev: true})
	}

	if block := ddevDatabaseBlock.FindStringSubmatch(content); block != nil && !ddevOmits(content, "db") {
		if database, ok := ddevDatabases[strings.ToLower(yamlValue(dedent(block[1]), "type"))]; ok {
			terms = append(terms, Term{Name: database, Version: versionOf(yamlValue(dedent(block[1]), "version")), File: relative, Dev: true})
		}
	}

	if strings.EqualFold(yamlValue(content, "xdebug_enabled"), "true") {
		terms = append(terms, Term{Name: "Xdebug", File: relative, Dev: true})
	}

	return terms
}

// ddevOmits says whether omit_containers names a container.
func ddevOmits(content, container string) bool {
	match := ddevOmitted.FindStringSubmatch(content)

	if match == nil {
		return false
	}

	for _, name := range strings.Split(match[1], ",") {
		if strings.Trim(strings.TrimSpace(name), `"'`) == container {
			return true
		}
	}

	return false
}

// yamlValue is the plain value of a top-level key in simple YAML ("php_version: \"8.3\"" → "8.3"), empty without one.
func yamlValue(content, key string) string {
	pattern := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + `:[ \t]*["']?([^"'\s#]+)`)

	if match := pattern.FindStringSubmatch(content); match != nil {
		return match[1]
	}

	return ""
}

// dedent removes the indentation of a block's lines, so that its keys can be read as top-level ones.
func dedent(block string) string {
	lines := strings.Split(block, "\n")

	for index, line := range lines {
		lines[index] = strings.TrimLeft(line, " \t")
	}

	return strings.Join(lines, "\n")
}
