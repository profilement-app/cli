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

// anodosys reads ads.json, the configuration of Anodosys, a tool running a project's development containers: the
// services it requires with their versions and the images of its containers. Like DDEV's, these are development
// terms. A file of that name without Anodosys's keys ("require", "extensions") is something else and gives nothing.
func anodosys(file, relative string) []Term {
	var config map[string]json.RawMessage

	if json.Unmarshal([]byte(readFile(file)), &config) != nil {
		return nil
	}

	var required []string
	_ = json.Unmarshal(config["require"], &required)

	if _, ok := config["extensions"]; !ok && len(required) == 0 {
		return nil
	}

	terms := []Term{{Name: "Anodosys", File: relative, Dev: true, Quote: anodosysQuote(config), URL: "https://www.anodosys.app"}}

	for _, entry := range required {
		match := anodosysRequire.FindStringSubmatch(entry)

		if match == nil {
			continue
		}

		for _, name := range anodosysServices[strings.ToLower(path.Base(match[1]))] {
			terms = append(terms, Term{Name: name, Version: versionOf(match[2]), File: relative, Dev: true})
		}
	}

	for _, key := range sortedKeys(config) {
		raw := config[key]

		if key == "require" || key == "extensions" {
			continue
		}

		var container struct {
			ImageName string `json:"imageName"`
			ImageTag  string `json:"imageTag"`
		}

		if json.Unmarshal(raw, &container) != nil || container.ImageName == "" {
			continue
		}

		if name, ok := images[strings.ToLower(container.ImageName)]; ok {
			terms = append(terms, Term{Name: name, Version: versionOf(container.ImageTag), File: relative, Dev: true})
		}
	}

	return terms
}

// anodosysQuote is what makes the file Anodosys's, on one line: its "extensions", else its "require".
func anodosysQuote(config map[string]json.RawMessage) string {
	for _, key := range []string{"extensions", "require"} {
		var compact bytes.Buffer

		if raw, ok := config[key]; ok && json.Compact(&compact, raw) == nil {
			return `"` + key + `": ` + compact.String()
		}
	}

	return ""
}
