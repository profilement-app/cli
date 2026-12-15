package scan

import (
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// anodosysServices are the services an Anodosys configuration requires, by the folder of the required file
// ("{{{fewedev}}}/database/postgresql/18.json" is PostgreSQL 18). A framework's own configuration ("laravel/13.5.json")
// is not taken: the project's lock file knows its exact version.
var anodosysServices = map[string][]string{
	"postgresql": {"PostgreSQL"}, "mysql": {"MySQL"}, "mariadb": {"MariaDB"}, "mongodb": {"MongoDB"}, "redis": {"Redis"},
	"valkey": {"Valkey"}, "memcached": {"Memcached"}, "elasticsearch": {"Elasticsearch"}, "opensearch": {"OpenSearch"},
	"solr": {"Apache Solr"}, "rabbitmq": {"RabbitMQ"}, "nginx": {"nginx"}, "apache": {"Apache HTTP Server"},
	"varnish": {"Varnish"}, "nodejs": {"Node.js"}, "mailcatcher": {"MailCatcher"}, "mailpit": {"Mailpit"},
	"mailhog": {"MailHog"}, "fpm": {"PHP", "PHP-FPM"}, "cli": {"PHP"}, "magnolia": {"Magnolia"},
}

var anodosysRequire = regexp.MustCompile(`^\{\{\{\w+\}\}\}/(.+)/([^/]+)\.json$`)

// cosysesCall is a Cosyses installation in a container's "containerInstall": "cosyses Redis 6.0 --bindAddress …".
var cosysesCall = regexp.MustCompile(`\bcosyses\s+([A-Za-z][\w.+-]*)\s+v?(\d+(?:\.\d+)*)`)

// cosysesApplications are the products of Cosyses's applications beside anodosysServices' names, by lower-case name.
var cosysesApplications = map[string][]string{
	"sqlserver": {"Microsoft SQL Server"}, "dotnet": {".NET"}, "node.js": {"Node.js"}, "php": {"PHP"}, "java": {"Java"},
	"go": {"Go"}, "python": {"Python"}, "composer": {"PHP Composer"}, "mongodb": {"MongoDB"}, "oracle": {"Oracle Database"},
}

// anodosys reads ads.json, the configuration of Anodosys, a tool running a project's development containers: the
// services it requires with their versions (from an extension's files, or the Cosyses routines its containers install)
// and the images of its containers. Like DDEV's, these are development terms. A file of that name with neither
// Anodosys's extensions ("require", "extensions") nor its containers ("system", "imageName") is something else and
// gives nothing.
func anodosys(file, relative string) []Term {
	var config map[string]json.RawMessage

	if json.Unmarshal([]byte(readFile(file)), &config) != nil {
		return nil
	}

	var required []string
	_ = json.Unmarshal(config["require"], &required)

	var system struct {
		ServerNames []string `json:"serverNames"`
	}
	_ = json.Unmarshal(config["system"], &system)

	var services, imageTerms []Term

	for _, entry := range required {
		match := anodosysRequire.FindStringSubmatch(entry)

		if match == nil {
			continue
		}

		for _, name := range anodosysServices[strings.ToLower(path.Base(match[1]))] {
			services = append(services, Term{Name: name, Version: versionOf(match[2]), File: relative, Dev: true})
		}
	}

	containers := 0

	for _, key := range sortedKeys(config) {
		if key == "require" || key == "extensions" {
			continue
		}

		var container struct {
			ImageName string          `json:"imageName"`
			ImageTag  string          `json:"imageTag"`
			Install   json.RawMessage `json:"containerInstall"`
		}

		if json.Unmarshal(config[key], &container) != nil || container.ImageName == "" {
			continue
		}

		containers++

		if name, ok := images[strings.ToLower(container.ImageName)]; ok {
			imageTerms = append(imageTerms, Term{Name: name, Version: versionOf(container.ImageTag), File: relative, Dev: true})
		}

		services = append(services, cosysesInstalls(container.Install, relative)...)
	}

	_, extensions := config["extensions"]

	if !extensions && len(required) == 0 && len(system.ServerNames) == 0 && containers == 0 {
		return nil
	}

	terms := []Term{{Name: "Anodosys", File: relative, Dev: true, Quote: anodosysQuote(config), URL: "https://www.anodosys.app"}}

	return append(append(terms, services...), imageTerms...)
}

// cosysesInstalls are the products a container's "containerInstall" (a command or a list of them) installs with
// Cosyses, with their versions. Cosyses itself is no product of the project.
func cosysesInstalls(raw json.RawMessage, relative string) []Term {
	var commands []string

	if json.Unmarshal(raw, &commands) != nil {
		var command string

		if json.Unmarshal(raw, &command) != nil {
			return nil
		}

		commands = []string{command}
	}

	var terms []Term

	for _, command := range commands {
		for _, match := range cosysesCall.FindAllStringSubmatch(command, -1) {
			application := strings.ToLower(match[1])
			names := cosysesApplications[application]

			if names == nil {
				names = anodosysServices[application]
			}

			for _, name := range names {
				terms = append(terms, Term{Name: name, Version: match[2], File: relative, Dev: true})
			}
		}
	}

	return terms
}

// anodosysQuote is what makes the file Anodosys's, on one line: its "extensions", else its "require", else its
// "system" (a setup without extensions).
func anodosysQuote(config map[string]json.RawMessage) string {
	for _, key := range []string{"extensions", "require", "system"} {
		var compact bytes.Buffer

		if raw, ok := config[key]; ok && json.Compact(&compact, raw) == nil {
			return `"` + key + `": ` + compact.String()
		}
	}

	return ""
}
