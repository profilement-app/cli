package scan

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// versionPattern finds the first version number in a constraint ("^8.3" → "8.3", ">=3.10,<4" → "3.10").
var versionPattern = regexp.MustCompile(`\d+(?:\.\d+){0,3}`)

// versionOf is the first version number of a constraint or tag, empty when it has none.
func versionOf(constraint string) string {
	return versionPattern.FindString(strings.TrimPrefix(strings.TrimSpace(constraint), "v"))
}

// sortedKeys are a map's keys in order (Go's map order is random; the results must not be).
func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))

	for key := range values {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}

// sibling is a file beside another one ("composer.lock" beside "composer.json").
func sibling(path, name string) string {
	return filepath.Join(filepath.Dir(path), name)
}

// composer reads composer.json and the exact versions of composer.lock; also the PHP extensions it requires that name a
// product (ext-pdo_odbc: ODBC), and the packages it does not require itself but its own code imports (Guzzle, Monolog,
// PSR-18 by way of other packages), if they have a known name.
func composer(path, relative string) []Term {
	var manifest struct {
		Require     map[string]string `json:"require"`
		RequireDev  map[string]string `json:"require-dev"`
		Autoload    json.RawMessage   `json:"autoload"`
		AutoloadDev json.RawMessage   `json:"autoload-dev"`
	}

	if json.Unmarshal([]byte(readFile(path)), &manifest) != nil {
		return nil
	}

	type lockedPackage struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Dist    struct {
			Type string `json:"type"`
		} `json:"dist"`
		Source struct {
			URL string `json:"url"`
		} `json:"source"`
		// Extra is free-form; only its "label" is read (lockedLabel()).
		Extra    json.RawMessage `json:"extra"`
		Autoload json.RawMessage `json:"autoload"`
	}

	var lock struct {
		Packages    []lockedPackage `json:"packages"`
		PackagesDev []lockedPackage `json:"packages-dev"`
	}

	locked := map[string]string{}
	labels := map[string]string{}
	// own are the project's own code, no products it uses: the packages of a "path" repository, and those only cloned
	// from a private Git server (privatePackage()).
	own := map[string]bool{}
	hasLock := json.Unmarshal([]byte(readFile(sibling(path, "composer.lock"))), &lock) == nil

	if hasLock {
		for _, item := range append(lock.Packages, lock.PackagesDev...) {
			name := strings.ToLower(item.Name)
			locked[name] = versionOf(item.Version)
			labels[name] = lockedLabel(item.Extra)
			own[name] = item.Dist.Type == "path" || (item.Dist.Type == "" && privatePackage(item.Source.URL))
		}
	}

	var terms []Term
	direct := map[string]bool{}
	add := func(packages map[string]string, dev bool) {
		for _, name := range sortedKeys(packages) {
			constraint := packages[name]
			lower := strings.ToLower(name)
			direct[lower] = true

			switch {
			case lower == "php":
				terms = append(terms, Term{Name: "PHP", Version: versionOf(constraint), File: relative, Dev: dev})
			case strings.HasPrefix(lower, "ext-"):
				if product, ok := phpExtensions[strings.TrimPrefix(lower, "ext-")]; ok {
					terms = append(terms, Term{Name: product, Package: lower, File: relative, Dev: dev})
				}
			case strings.HasPrefix(lower, "lib-") || !strings.Contains(lower, "/") || own[lower]:
				// Platform packages and the project's own packages are no products it uses.
			default:
				version := locked[lower]

				if version == "" {
					version = versionOf(constraint)
				}

				name, known := knownName("composer", lower)
				var guesses []string

				// A plugin's label ("Fancy Payments") names it better than its package ("store.example.com/fancypayments").
				if !known && labels[lower] != "" {
					name = labels[lower]
					guesses = labelGuesses(name, lower)
				}

				terms = append(terms, Term{Name: name, Package: lower, Version: version, File: relative, Dev: dev, Guesses: guesses})

				for _, also := range alsoNames[lower] {
					terms = append(terms, Term{Name: also, Package: lower, File: relative, Dev: dev})
				}
			}
		}
	}

	add(manifest.Require, false)
	add(manifest.RequireDev, true)
	// "PHP Composer": the catalog takes a bare "Composer" only beside PHP words, and a lookup sends none.
	terms = append(terms, Term{Name: "PHP Composer", File: relative, Dev: true})

	if !hasLock {
		return terms
	}

	// Indirect packages with a known name: only those the project's own code imports count.
	type indirect struct {
		pkg, name  string
		dev        bool
		namespaces []string
	}

	var candidates []indirect

	for index, item := range append(lock.Packages, lock.PackagesDev...) {
		lower := strings.ToLower(item.Name)
		name, known := knownName("composer", lower)

		// Symfony's components are what other frameworks are built on (Laravel's Request is Symfony's): a project's
		// code importing them makes no Symfony project; Symfony itself is required directly.
		if direct[lower] || own[lower] || !known || strings.HasPrefix(lower, "symfony/") {
			continue
		}

		if namespaces := autoloadNamespaces(item.Autoload); len(namespaces) > 0 {
			candidates = append(candidates, indirect{pkg: lower, name: name, dev: index >= len(lock.Packages), namespaces: namespaces})
		}
	}

	if len(candidates) == 0 {
		return terms
	}

	base := filepath.Dir(path)
	imports := phpImports(base, filepath.Dir(relative), autoloadDirs(manifest.Autoload), autoloadDirs(manifest.AutoloadDev))

	for _, candidate := range candidates {
		for _, namespace := range candidate.namespaces {
			if by, ok := imports[strings.ToLower(namespace)]; ok {
				terms = append(terms, Term{Name: candidate.name, Package: candidate.pkg, Version: locked[candidate.pkg], File: by.file, Dev: candidate.dev || !by.main})

				break
			}
		}
	}

	return terms
}

// phpExtensions are the PHP extensions (composer.json's "ext-…") that name a product or protocol the project uses.
var phpExtensions = map[string]string{
	"pdo_odbc": "ODBC", "odbc": "ODBC", "redis": "Redis", "mongodb": "MongoDB", "mongo": "MongoDB", "amqp": "RabbitMQ",
	"pdo_pgsql": "PostgreSQL", "pgsql": "PostgreSQL", "pdo_mysql": "MySQL", "mysqli": "MySQL", "pdo_sqlite": "SQLite",
	"sqlite3": "SQLite", "sqlsrv": "Microsoft SQL Server", "pdo_sqlsrv": "Microsoft SQL Server", "oci8": "Oracle Database",
	"pdo_oci": "Oracle Database", "pdo_firebird": "Firebird", "ibm_db2": "IBM Db2", "pdo_ibm": "IBM Db2",
	"imagick": "ImageMagick", "soap": "SOAP", "ldap": "LDAP", "grpc": "gRPC", "protobuf": "Protocol Buffers",
	"swoole": "Swoole", "openswoole": "OpenSwoole", "memcached": "Memcached", "rdkafka": "Apache Kafka", "ssh2": "SSH",
	"ftp": "FTP", "imap": "IMAP", "snmp": "SNMP", "xsl": "XSLT", "zmq": "ZeroMQ", "couchbase": "Couchbase",
	"cassandra": "Apache Cassandra", "xdebug": "Xdebug", "pcov": "PCOV", "apcu": "APCu", "newrelic": "New Relic",
	"ddtrace": "Datadog", "blackfire": "Blackfire", "zend-opcache": "OPcache", "opcache": "OPcache",
}

// alsoNames are products a package brings besides its own name ("league/flysystem-sftp-v3": Flysystem and SFTP).
var alsoNames = map[string][]string{
	"league/flysystem-sftp-v3": {"SFTP"}, "league/flysystem-sftp": {"SFTP"}, "league/flysystem-ftp": {"FTP"},
	"league/flysystem-aws-s3-v3": {"Amazon S3"}, "league/flysystem-google-cloud-storage": {"Google Cloud Storage"},
	"league/flysystem-azure-blob-storage": {"Azure Blob Storage"},
	// Quarkus's extensions and Spring Boot's starters bring the product they connect to.
	"io.quarkus:quarkus-jdbc-postgresql": {"PostgreSQL"}, "io.quarkus:quarkus-reactive-pg-client": {"PostgreSQL"},
	"io.quarkus:quarkus-jdbc-mysql": {"MySQL"}, "io.quarkus:quarkus-jdbc-mariadb": {"MariaDB"},
	"io.quarkus:quarkus-jdbc-oracle": {"Oracle Database"}, "io.quarkus:quarkus-jdbc-mssql": {"Microsoft SQL Server"},
	"io.quarkus:quarkus-hibernate-orm": {"Hibernate"}, "io.quarkus:quarkus-hibernate-orm-panache": {"Hibernate", "Panache"},
	"io.quarkus:quarkus-rest-jackson": {"Jackson"}, "io.quarkus:quarkus-rest-client-jackson": {"Jackson"},
	"io.quarkus:quarkus-resteasy-jackson": {"Jackson"}, "io.quarkus:quarkus-smallrye-health": {"MicroProfile Health"},
	"io.quarkus:quarkus-smallrye-openapi": {"OpenAPI"}, "io.quarkus:quarkus-junit": {"JUnit"},
	"io.quarkus:quarkus-junit5": {"JUnit"}, "io.quarkus:quarkus-kafka-client": {"Apache Kafka"},
	"io.quarkus:quarkus-messaging-kafka": {"Apache Kafka"}, "io.quarkus:quarkus-redis-client": {"Redis"},
	"io.quarkus:quarkus-mongodb-client": {"MongoDB"}, "io.quarkus:quarkus-oidc": {"OpenID Connect"},
	"io.quarkus:quarkus-micrometer": {"Micrometer"}, "io.quarkus:quarkus-opentelemetry": {"OpenTelemetry"},
	"io.quarkus:quarkus-hibernate-validator": {"Hibernate Validator"}, "io.quarkus:quarkus-swagger-ui": {"Swagger UI"},
	"io.quarkiverse.langchain4j:quarkus-langchain4j-openai": {"OpenAI API"},
	"io.quarkiverse.langchain4j:quarkus-langchain4j-ollama": {"Ollama"}, "dev.langchain4j:langchain4j-open-ai": {"OpenAI API"},
	"io.quarkus:quarkus-grpc": {"gRPC"}, "io.quarkus:quarkus-flyway": {"Flyway"}, "io.quarkus:quarkus-liquibase": {"Liquibase"},
	"org.flywaydb:flyway-database-postgresql": {"PostgreSQL"}, "org.flywaydb:flyway-mysql": {"MySQL"},
	"org.springframework.boot:spring-boot-starter-data-jpa":     {"Hibernate"},
	"org.springframework.boot:spring-boot-starter-data-redis":   {"Redis"},
	"org.springframework.boot:spring-boot-starter-data-mongodb": {"MongoDB"},
	"org.springframework.boot:spring-boot-starter-amqp":         {"RabbitMQ"},
	"org.springframework.boot:spring-boot-starter-thymeleaf":    {"Thymeleaf"},
	"org.springframework.boot:spring-boot-starter-security":     {"Spring Security"},
	// Ktor's server engines.
	"io.ktor:ktor-server-netty": {"Netty"}, "io.ktor:ktor-server-jetty": {"Jetty"}, "io.ktor:ktor-server-tomcat": {"Apache Tomcat"},
	"io.ktor:ktor-server-jetty-jakarta": {"Jetty"}, "io.ktor:ktor-server-tomcat-jakarta": {"Apache Tomcat"},
	// Entity Framework Core's database providers, and the .NET clients of a service.
	"microsoft.entityframeworkcore.sqlserver": {"Microsoft SQL Server"}, "npgsql.entityframeworkcore.postgresql": {"PostgreSQL"},
	"pomelo.entityframeworkcore.mysql": {"MySQL"}, "microsoft.entityframeworkcore.sqlite": {"SQLite"},
	"stackexchange.redis": {"Redis"}, "microsoft.data.sqlclient": {"Microsoft SQL Server"}, "npgsql": {"PostgreSQL"},
	// .NET Aspire's integrations bring the client they configure and its service.
	"aspire.npgsql.entityframeworkcore.postgresql": {"Npgsql", "Entity Framework Core", "PostgreSQL"},
	"aspire.npgsql": {"Npgsql", "PostgreSQL"}, "aspire.stackexchange.redis": {"StackExchange.Redis", "Redis"},
	"aspire.microsoft.entityframeworkcore.sqlserver": {"Entity Framework Core", "Microsoft SQL Server"},
	"aspire.hosting.nodejs":                          {"Node.js"},
}

// withAlsoNames is a package's term followed by the products alsoNames says it brings, without versions.
func withAlsoNames(term Term) []Term {
	terms := []Term{term}

	for _, also := range alsoNames[term.Package] {
		terms = append(terms, Term{Name: also, Package: term.Package, File: term.File, Dev: term.Dev})
	}

	return terms
}

// publicGitHosts are where public packages are cloned from.
var publicGitHosts = []string{"github.com", "gitlab.com", "bitbucket.org", "codeberg.org", "git.drupalcode.org"}

// privatePackage says a package without a download is cloned from a Git server that is no public one
// ("https://git.example.com/shop/module-checkout", "git@git.example.com:shop/theme.git"): the company's own module,
// no product the project uses. A commercial package comes as a download from its seller's repository instead.
func privatePackage(source string) bool {
	if source == "" {
		return false
	}

	host := source

	if _, rest, ok := strings.Cut(host, "://"); ok {
		host = rest
	}

	if _, rest, ok := strings.Cut(host, "@"); ok {
		host = rest
	}

	host, _, _ = strings.Cut(host, "/")
	host, _, _ = strings.Cut(host, ":")
	host = strings.ToLower(host)

	for _, public := range publicGitHosts {
		if host == public || strings.HasSuffix(host, "."+public) {
			return false
		}
	}

	return true
}

// labelWords say nothing about the product a plugin connects to.
var labelWords = map[string]bool{"the": true, "plugin": true, "shopware": true, "magento": true, "app": true,
	"extension": true, "module": true, "theme": true, "custom": true, "advanced": true, "pro": true, "premium": true}

var plainWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9.+-]{2,}$`)

// labelGuesses are the names a labelled plugin's product may have: the label's first word when it is written like a
// name ("Mollie Payments" → "Mollie", "SMTP server configuration" → "SMTP"; not "Checking the language …"), and the
// package's own part when it is one plain word ("acme/matomo" → "matomo").
func labelGuesses(label, pkg string) []string {
	var guesses []string

	// A one-word label is sent as the term itself already.
	first, _, more := strings.Cut(label, " ")
	lowerFirst := strings.ToLower(first)

	if more && plainWord.MatchString(first) && first[0] >= 'A' && first[0] <= 'Z' && !labelWords[lowerFirst] && !commonWords[lowerFirst] {
		guesses = append(guesses, first)
	}

	part := pkg[strings.LastIndex(pkg, "/")+1:]

	if plainWord.MatchString(part) && !labelWords[part] && !strings.EqualFold(part, label) &&
		(len(guesses) == 0 || !strings.EqualFold(part, guesses[0])) {
		guesses = append(guesses, part)
	}

	return guesses
}

// commonWords start labels without naming a product ("Checking the language …", "Restrict customer account").
var commonWords = map[string]bool{"checking": true, "restrict": true, "files": true, "language": true, "dynamic": true,
	"article": true, "product": true, "customer": true, "order": true, "simple": true, "easy": true, "smart": true,
	"better": true, "additional": true, "extended": true, "show": true, "hide": true, "add": true, "set": true,
	"enable": true, "disable": true, "auto": true, "automatic": true, "multi": true, "cms": true, "security": true}

// lockedLabel is the English label a package's "extra" gives (Shopware's plugins: {"label": {"en-GB": …}}), else its
// only or first label, cut to its short name (shortLabel()); empty without one.
func lockedLabel(extra json.RawMessage) string {
	return shortLabel(fullLabel(extra))
}

// shortLabel is the name a label ends with after a description of the plugin: "Checking the language of the visitor
// with optional redirect - LanguageDetector" is LanguageDetector. Only a description of four words or more is cut
// off, and only for a name of up to three words: "Mollie - Payments" stays as it is.
func shortLabel(label string) string {
	for _, dash := range []string{" - ", " – ", " — "} {
		at := strings.LastIndex(label, dash)

		if at < 0 {
			continue
		}

		description, name := label[:at], strings.TrimSpace(label[at+len(dash):])

		if len(strings.Fields(description)) >= 4 && name != "" && len(strings.Fields(name)) <= 3 {
			return name
		}
	}

	return label
}

// fullLabel is the English label a package's "extra" gives, else its only or first label; empty without one.
func fullLabel(extra json.RawMessage) string {
	var fields struct {
		Label json.RawMessage `json:"label"`
	}

	if len(extra) == 0 || json.Unmarshal(extra, &fields) != nil || len(fields.Label) == 0 {
		return ""
	}

	var label string

	if json.Unmarshal(fields.Label, &label) == nil {
		return strings.TrimSpace(label)
	}

	var byLanguage map[string]string

	if json.Unmarshal(fields.Label, &byLanguage) != nil {
		return ""
	}

	for _, language := range []string{"en-GB", "en-US", "en"} {
		if label := strings.TrimSpace(byLanguage[language]); label != "" {
			return label
		}
	}

	for _, language := range sortedKeys(byLanguage) {
		if label := strings.TrimSpace(byLanguage[language]); label != "" {
			return label
		}
	}

	return ""
}

// npm reads package.json and the exact versions of package-lock.json, yarn.lock or pnpm-lock.yaml.
func npm(path, relative string) []Term {
	var manifest struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Engines         map[string]string `json:"engines"`
	}

	if json.Unmarshal([]byte(readFile(path)), &manifest) != nil {
		return nil
	}

	locked := npmLocked(path)
	var terms []Term
	add := func(packages map[string]string, dev bool) {
		for _, name := range sortedKeys(packages) {
			constraint := packages[name]
			lower := strings.ToLower(name)
			version := locked[lower]

			if version == "" {
				version = versionOf(constraint)
			}

			terms = append(terms, Term{Name: displayName("npm", lower), Package: lower, Version: version, File: relative, Dev: dev})
		}
	}

	add(manifest.Dependencies, false)
	add(manifest.DevDependencies, true)

	if node, ok := manifest.Engines["node"]; ok {
		terms = append(terms, Term{Name: "Node.js", Version: versionOf(node), File: relative})
	} else {
		terms = append(terms, Term{Name: "Node.js", File: relative})
	}

	switch {
	case readFile(sibling(path, "yarn.lock")) != "":
		terms = append(terms, Term{Name: "Yarn", File: relative, Dev: true})
	case readFile(sibling(path, "pnpm-lock.yaml")) != "":
		terms = append(terms, Term{Name: "pnpm", File: relative, Dev: true})
	default:
		terms = append(terms, Term{Name: "npm", File: relative, Dev: true})
	}

	return terms
}

var (
	yarnEntry = regexp.MustCompile(`(?m)^"?(@?[^@\s"]+)@[^\n]*:\n\s+version:? "?([^"\s]+)"?`)
	pnpmEntry = regexp.MustCompile(`(?m)^\s{2}'?/?(@?[^@\s']+)@(\d[^:'(\s]*)`)
)

// npmLocked are the exact versions a lock file beside package.json pins, by package name.
func npmLocked(path string) map[string]string {
	locked := map[string]string{}
	var lock struct {
		Packages     map[string]struct{ Version string } `json:"packages"`
		Dependencies map[string]struct{ Version string } `json:"dependencies"`
	}

	if json.Unmarshal([]byte(readFile(sibling(path, "package-lock.json"))), &lock) == nil {
		for key, item := range lock.Packages {
			// Only the packages installed at the top ("node_modules/react", not nested ones).
			if name, ok := strings.CutPrefix(key, "node_modules/"); ok && !strings.Contains(name, "/node_modules/") {
				locked[strings.ToLower(name)] = item.Version
			}
		}

		for name, item := range lock.Dependencies {
			if _, ok := locked[strings.ToLower(name)]; !ok {
				locked[strings.ToLower(name)] = item.Version
			}
		}
	}

	for _, match := range yarnEntry.FindAllStringSubmatch(readFile(sibling(path, "yarn.lock")), -1) {
		if _, ok := locked[strings.ToLower(match[1])]; !ok {
			locked[strings.ToLower(match[1])] = match[2]
		}
	}

	for _, match := range pnpmEntry.FindAllStringSubmatch(readFile(sibling(path, "pnpm-lock.yaml")), -1) {
		if _, ok := locked[strings.ToLower(match[1])]; !ok {
			locked[strings.ToLower(match[1])] = match[2]
		}
	}

	return locked
}

var (
	goDirective = regexp.MustCompile(`(?m)^go\s+(\d+(?:\.\d+)*)`)
	goRequire   = regexp.MustCompile(`(?m)^\s*(?:require\s+)?([a-zA-Z0-9.\-_~]+\.[a-z]{2,}/[^\s]+)\s+v(\d[^\s]*)(.*)$`)
)

// goModules reads go.mod: the Go version and the modules it requires directly.
func goModules(path, relative string) []Term {
	content := readFile(path)
	var terms []Term

	if match := goDirective.FindStringSubmatch(content); match != nil {
		terms = append(terms, Term{Name: "Go", Version: match[1], File: relative})
	}

	for _, match := range goRequire.FindAllStringSubmatch(content, -1) {
		if strings.Contains(match[3], "// indirect") {
			continue
		}

		lower := strings.ToLower(match[1])
		terms = append(terms, Term{Name: displayName("go", lower), Package: lower, Version: versionOf(match[2]), File: relative})
	}

	return terms
}

var requirementLine = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._\-]*)(?:\[[^\]]*\])?\s*(?:[=~<>!]=?\s*([0-9][^\s,;]*))?`)

// pythonRequirements reads a requirements file: one package a line.
func pythonRequirements(path, relative string) []Term {
	var terms []Term
	dev := strings.Contains(strings.ToLower(filepath.Base(path)), "dev") || strings.Contains(strings.ToLower(filepath.Base(path)), "test")

	for _, line := range strings.Split(readFile(path), "\n") {
		line = strings.TrimSpace(line)

		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") || strings.Contains(line, "://") {
			continue
		}

		if match := requirementLine.FindStringSubmatch(line); match != nil {
			lower := strings.ToLower(match[1])
			terms = append(terms, Term{Name: displayName("pypi", lower), Package: lower, Version: versionOf(match[2]), File: relative, Dev: dev})
		}
	}

	return append(terms, Term{Name: "Python", File: relative})
}

var (
	tomlSection      = regexp.MustCompile(`(?m)^\[([^\]]+)\]\s*$`)
	tomlKeyValue     = regexp.MustCompile(`(?m)^([A-Za-z0-9_.\-]+)\s*=\s*(.+)$`)
	tomlQuoted       = regexp.MustCompile(`"([^"]+)"`)
	pythonDependency = regexp.MustCompile(`(?s)dependencies\s*=\s*\[(.*?)\]`)
)

// tomlSections splits a TOML file into its sections' bodies, by name ("" for the top).
func tomlSections(content string) map[string]string {
	sections := map[string]string{}
	indexes := tomlSection.FindAllStringSubmatchIndex(content, -1)
	start, name := 0, ""

	for _, index := range indexes {
		sections[name] += content[start:index[0]]
		name, start = content[index[2]:index[3]], index[1]
	}

	sections[name] += content[start:]

	return sections
}

// pyproject reads pyproject.toml: [project] dependencies and requires-python, Poetry's dependencies.
func pyproject(path, relative string) []Term {
	sections := tomlSections(readFile(path))
	terms := []Term{{Name: "Python", File: relative}}

	if match := regexp.MustCompile(`requires-python\s*=\s*"([^"]+)"`).FindStringSubmatch(sections["project"]); match != nil {
		terms[0].Version = versionOf(match[1])
	}

	if match := pythonDependency.FindStringSubmatch(sections["project"]); match != nil {
		for _, quoted := range tomlQuoted.FindAllStringSubmatch(match[1], -1) {
			if requirement := requirementLine.FindStringSubmatch(quoted[1]); requirement != nil {
				lower := strings.ToLower(requirement[1])
				terms = append(terms, Term{Name: displayName("pypi", lower), Package: lower, Version: versionOf(requirement[2]), File: relative})
			}
		}
	}

	poetry := map[string]bool{"tool.poetry.dependencies": false, "tool.poetry.dev-dependencies": true, "tool.poetry.group.dev.dependencies": true}

	for _, section := range sortedKeys(poetry) {
		dev := poetry[section]

		for _, match := range tomlKeyValue.FindAllStringSubmatch(sections[section], -1) {
			lower := strings.ToLower(match[1])

			if lower == "python" {
				terms[0].Version = versionOf(match[2])

				continue
			}

			terms = append(terms, Term{Name: displayName("pypi", lower), Package: lower, Version: versionOf(match[2]), File: relative, Dev: dev})
		}
	}

	if sections["tool.poetry"] != "" {
		terms = append(terms, Term{Name: "Poetry", File: relative, Dev: true})
	}

	return terms
}

var (
	gemLine     = regexp.MustCompile(`(?m)^\s*gem\s+['"]([^'"]+)['"](?:\s*,\s*['"]([^'"]+)['"])?`)
	gemLocked   = regexp.MustCompile(`(?m)^    ([a-zA-Z0-9_\-]+) \(([0-9][^)]*)\)`)
	rubyVersion = regexp.MustCompile(`(?m)^\s*ruby\s+['"]([^'"]+)['"]`)
)

// gemfile reads a Gemfile and the exact versions of Gemfile.lock.
func gemfile(path, relative string) []Term {
	content := readFile(path)
	locked := map[string]string{}

	for _, match := range gemLocked.FindAllStringSubmatch(readFile(sibling(path, "Gemfile.lock")), -1) {
		locked[strings.ToLower(match[1])] = versionOf(match[2])
	}

	terms := []Term{{Name: "Ruby", File: relative}, {Name: "Bundler", File: relative, Dev: true}}

	if match := rubyVersion.FindStringSubmatch(content); match != nil {
		terms[0].Version = versionOf(match[1])
	}

	for _, match := range gemLine.FindAllStringSubmatch(content, -1) {
		lower := strings.ToLower(match[1])
		version := locked[lower]

		if version == "" {
			version = versionOf(match[2])
		}

		terms = append(terms, Term{Name: displayName("rubygems", lower), Package: lower, Version: version, File: relative})
	}

	return terms
}

var (
	mavenDependency = regexp.MustCompile(`(?s)<dependency>(.*?)</dependency>`)
	mavenParent     = regexp.MustCompile(`(?s)<parent>(.*?)</parent>`)
	xmlTag          = func(tag string) *regexp.Regexp {
		return regexp.MustCompile(`<` + tag + `>\s*([^<]+?)\s*</` + tag + `>`)
	}
	mavenGroup    = xmlTag("groupId")
	mavenArtifact = xmlTag("artifactId")
	mavenVersion  = xmlTag("version")
	mavenScope    = xmlTag("scope")
	javaVersion   = regexp.MustCompile(`<(?:java\.version|maven\.compiler\.(?:source|release))>\s*([0-9.]+)\s*<`)
	// mavenProperties is the <properties> block; mavenProperty one value in it.
	mavenProperties = regexp.MustCompile(`(?s)<properties>(.*?)</properties>`)
	mavenProperty   = regexp.MustCompile(`<([A-Za-z0-9._-]+)>\s*([^<]*?)\s*</([A-Za-z0-9._-]+)>`)
	mavenReference  = regexp.MustCompile(`^\$\{([^}]+)\}$`)
)

// mavenPropertiesOf are the pom's own properties ("quarkus.platform.version": "4.0.2"), so a version written as
// "${quarkus.platform.version}" is read.
func mavenPropertiesOf(content string) map[string]string {
	properties := map[string]string{}

	if block := mavenProperties.FindStringSubmatch(content); block != nil {
		for _, match := range mavenProperty.FindAllStringSubmatch(block[1], -1) {
			if match[1] == match[3] {
				properties[match[1]] = match[2]
			}
		}
	}

	return properties
}

// maven reads pom.xml: the parent (Spring Boot), the Java version and the dependencies.
func maven(path, relative string) []Term {
	content := readFile(path)
	terms := []Term{{Name: "Java", File: relative}, {Name: "Maven", File: relative, Dev: true}}

	if match := javaVersion.FindStringSubmatch(content); match != nil {
		terms[0].Version = match[1]
	}

	properties := mavenPropertiesOf(content)
	own := mavenOwnGroup(path, content)
	ownGroup := func(body string) bool {
		match := mavenGroup.FindStringSubmatch(body)

		return own != "" && match != nil && strings.EqualFold(match[1], own)
	}

	// The project's own parent and modules are no products it uses.
	if parent := mavenParent.FindStringSubmatch(content); parent != nil && !ownGroup(parent[1]) {
		terms = append(terms, mavenTerms(parent[1], relative, properties)...)
	}

	for _, dependency := range mavenDependency.FindAllStringSubmatch(content, -1) {
		if !ownGroup(dependency[1]) {
			terms = append(terms, mavenTerms(dependency[1], relative, properties)...)
		}
	}

	return terms
}

// mavenOwnBlocks are the parts of a pom naming other projects: its parent, dependencies and plugins.
var mavenOwnBlocks = regexp.MustCompile(`(?s)<parent>.*?</parent>|<dependencies>.*?</dependencies>|<dependencyManagement>.*?</dependencyManagement>|<build>.*?</build>|<profiles>.*?</profiles>|<reporting>.*?</reporting>`)

// mavenOwnGroup is the project's own groupId: the pom's, else its parent's when the parent's pom lies in the folder
// above (a module of the project inherits it); empty when neither is known.
func mavenOwnGroup(path, content string) string {
	if match := mavenGroup.FindStringSubmatch(mavenOwnBlocks.ReplaceAllString(content, "")); match != nil {
		return match[1]
	}

	parent := mavenParent.FindStringSubmatch(content)

	if parent == nil {
		return ""
	}

	group, artifact := mavenGroup.FindStringSubmatch(parent[1]), mavenArtifact.FindStringSubmatch(parent[1])
	above := readFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "pom.xml"))
	aboveArtifact := mavenArtifact.FindStringSubmatch(mavenOwnBlocks.ReplaceAllString(above, ""))

	if group == nil || artifact == nil || aboveArtifact == nil || aboveArtifact[1] != artifact[1] {
		return ""
	}

	return group[1]
}

// mavenTerms are a dependency's product and those it brings besides (alsoNames); a version given by a property is
// read from properties.
func mavenTerms(body, relative string, properties map[string]string) []Term {
	field := func(pattern *regexp.Regexp) string {
		if match := pattern.FindStringSubmatch(body); match != nil {
			return match[1]
		}

		return ""
	}
	coordinates := strings.ToLower(field(mavenGroup) + ":" + field(mavenArtifact))
	version := field(mavenVersion)

	if reference := mavenReference.FindStringSubmatch(version); reference != nil {
		version = properties[reference[1]]
	}

	if strings.HasPrefix(version, "$") {
		version = ""
	}

	dev := field(mavenScope) == "test"
	terms := []Term{{Name: displayName("maven", coordinates), Package: coordinates, Version: versionOf(version), File: relative, Dev: dev}}

	for _, also := range alsoNames[coordinates] {
		terms = append(terms, Term{Name: also, Package: coordinates, File: relative, Dev: dev})
	}

	return terms
}

var (
	gradleDependency   = regexp.MustCompile(`(?m)^\s*(\w+)\s*\(?\s*['"]([^'":]+):([^'":]+)(?::([^'"]+))?['"]`)
	gradlePlugin       = regexp.MustCompile(`(?m)id\s*\(?\s*['"]([^'"]+)['"]\s*\)?\s*version\s*['"]([^'"]+)['"]`)
	gradleToolchain    = regexp.MustCompile(`(?:jvmToolchain\s*\(\s*|JavaLanguageVersion\.of\s*\(\s*)(\d+)`)
	catalogUse         = regexp.MustCompile(`(?m)^\s*(\w+)\s*\(?\s*(?:(?:(?:enforcedP|p)latform|variantOf)\s*\(\s*)?libs\.([\w.]+?)\s*\)`)
	catalogPlugin      = regexp.MustCompile(`alias\s*\(\s*libs\.plugins\.([\w.]+?)\s*\)`)
	catalogField       = regexp.MustCompile(`\b(module|group|name|id|version)\s*=\s*"([^"]+)"`)
	catalogReference   = regexp.MustCompile(`version(?:\.ref\s*=|\s*=\s*\{\s*ref\s*=)\s*"([^"]+)"`)
	catalogRange       = regexp.MustCompile(`version\s*=\s*\{[^}]*?(?:strictly|require|prefer)\s*=\s*"([^"]+)"`)
	catalogRichVersion = regexp.MustCompile(`(?:strictly|require|prefer)\s*=\s*"([^"]+)"`)
)

// gradle reads build.gradle(.kts): plugins with versions and the dependencies, those named through the build's
// version catalog (gradle/libs.versions.toml) included.
func gradle(path, relative string) []Term {
	content := readFile(path)
	terms := []Term{{Name: "Gradle", File: relative, Dev: true}}

	if strings.HasSuffix(path, ".kts") {
		terms = append(terms, Term{Name: "Kotlin", File: relative})
	}

	java := Term{Name: "Java", File: relative}

	if match := gradleToolchain.FindStringSubmatch(content); match != nil {
		java.Version = match[1]
	}

	if !strings.HasSuffix(path, ".kts") || java.Version != "" {
		terms = append(terms, java)
	}

	for _, match := range gradlePlugin.FindAllStringSubmatch(content, -1) {
		lower := strings.ToLower(match[1])
		terms = append(terms, Term{Name: displayName("gradle-plugin", lower), Package: lower, Version: versionOf(match[2]), File: relative})
	}

	for _, match := range gradleDependency.FindAllStringSubmatch(content, -1) {
		configuration := strings.ToLower(match[1])

		if !dependencyConfiguration(configuration) {
			continue
		}

		coordinates := strings.ToLower(match[2] + ":" + match[3])
		terms = append(terms, withAlsoNames(Term{Name: displayName("maven", coordinates), Package: coordinates, Version: versionOf(match[4]), File: relative, Dev: strings.HasPrefix(configuration, "test")})...)
	}

	catalog := versionCatalog(filepath.Dir(path))

	for _, match := range catalogPlugin.FindAllStringSubmatch(content, -1) {
		if plugin, ok := catalog.plugins[strings.ToLower(match[1])]; ok {
			terms = append(terms, Term{Name: displayName("gradle-plugin", plugin.name), Package: plugin.name, Version: versionOf(plugin.version), File: relative})
		}
	}

	for _, match := range catalogUse.FindAllStringSubmatch(content, -1) {
		configuration := strings.ToLower(match[1])

		if !dependencyConfiguration(configuration) {
			continue
		}

		accessor := strings.ToLower(match[2])
		aliases := []string{accessor}

		if bundle, ok := strings.CutPrefix(accessor, "bundles."); ok {
			aliases = catalog.bundles[bundle]
		}

		for _, alias := range aliases {
			if library, ok := catalog.libraries[alias]; ok {
				terms = append(terms, withAlsoNames(Term{Name: displayName("maven", library.name), Package: library.name, Version: versionOf(library.version), File: relative, Dev: strings.HasPrefix(configuration, "test")})...)
			}
		}
	}

	return terms
}

// dependencyConfiguration tells whether a Gradle configuration (implementation, testRuntimeOnly, api …) brings a
// dependency into the project, unlike e.g. kapt or detektPlugins.
func dependencyConfiguration(configuration string) bool {
	for _, word := range []string{"implementation", "api", "compile", "runtime"} {
		if strings.Contains(configuration, word) {
			return true
		}
	}

	return false
}

// catalogEntry is a library ("group:name") or a plugin (its id) of a Gradle version catalog, with its version.
type catalogEntry struct{ name, version string }

// gradleCatalog holds a version catalog's libraries, plugins and bundles by the accessor the build files use
// ("ktor-server-core" is libs.ktor.server.core).
type gradleCatalog struct {
	libraries, plugins map[string]catalogEntry
	bundles            map[string][]string
}

// versionCatalog reads gradle/libs.versions.toml of the build a build file belongs to: in the file's folder or one
// above it, up to the folder with settings.gradle(.kts) (a multi-project build keeps one catalog in its root).
func versionCatalog(folder string) gradleCatalog {
	catalog := gradleCatalog{libraries: map[string]catalogEntry{}, plugins: map[string]catalogEntry{}, bundles: map[string][]string{}}

	for range 5 {
		if content := readFile(filepath.Join(folder, "gradle", "libs.versions.toml")); content != "" {
			catalog.read(content)
			break
		}

		if fileExists(filepath.Join(folder, "settings.gradle")) || fileExists(filepath.Join(folder, "settings.gradle.kts")) {
			break
		}

		parent := filepath.Dir(folder)

		if parent == folder {
			break
		}

		folder = parent
	}

	return catalog
}

// read fills the catalog from a libs.versions.toml: [versions] give the versions version.ref names, [libraries] are
// "group:name:version" or tables with module or group and name, [plugins] "id:version" or tables with id.
func (catalog gradleCatalog) read(content string) {
	sections := tomlSections(content)
	versions := map[string]string{}

	for _, match := range tomlKeyValue.FindAllStringSubmatch(sections["versions"], -1) {
		value := strings.TrimSpace(match[2])

		if quoted := tomlQuoted.FindStringSubmatch(value); quoted != nil && strings.HasPrefix(value, `"`) {
			versions[match[1]] = quoted[1]
		} else if ranged := catalogRichVersion.FindStringSubmatch(value); ranged != nil {
			versions[match[1]] = ranged[1]
		}
	}

	entry := func(value string, library bool) (catalogEntry, bool) {
		value = strings.TrimSpace(value)

		if strings.HasPrefix(value, `"`) {
			parts := strings.Split(strings.Trim(value, `"`), ":")

			switch {
			case library && len(parts) >= 2:
				found := catalogEntry{name: parts[0] + ":" + parts[1]}

				if len(parts) > 2 {
					found.version = parts[2]
				}

				return found, true
			case !library && parts[0] != "":
				found := catalogEntry{name: parts[0]}

				if len(parts) > 1 {
					found.version = parts[1]
				}

				return found, true
			}

			return catalogEntry{}, false
		}

		fields := map[string]string{}

		for _, field := range catalogField.FindAllStringSubmatch(value, -1) {
			fields[field[1]] = field[2]
		}

		found := catalogEntry{version: fields["version"]}

		if reference := catalogReference.FindStringSubmatch(value); reference != nil {
			found.version = versions[reference[1]]
		} else if ranged := catalogRange.FindStringSubmatch(value); ranged != nil {
			found.version = ranged[1]
		}

		switch {
		case !library:
			found.name = fields["id"]
		case fields["module"] != "":
			found.name = fields["module"]
		case fields["group"] != "" && fields["name"] != "":
			found.name = fields["group"] + ":" + fields["name"]
		}

		return found, found.name != ""
	}

	for _, match := range tomlKeyValue.FindAllStringSubmatch(sections["libraries"], -1) {
		if found, ok := entry(match[2], true); ok {
			found.name = strings.ToLower(found.name)
			catalog.libraries[catalogAccessor(match[1])] = found
		}
	}

	for _, match := range tomlKeyValue.FindAllStringSubmatch(sections["plugins"], -1) {
		if found, ok := entry(match[2], false); ok {
			found.name = strings.ToLower(found.name)
			catalog.plugins[catalogAccessor(match[1])] = found
		}
	}

	for _, match := range tomlKeyValue.FindAllStringSubmatch(sections["bundles"], -1) {
		for _, quoted := range tomlQuoted.FindAllStringSubmatch(match[2], -1) {
			catalog.bundles[catalogAccessor(match[1])] = append(catalog.bundles[catalogAccessor(match[1])], catalogAccessor(quoted[1]))
		}
	}
}

// catalogAccessor is how a build file names a catalog alias: "ktor-server-core" and "ktor_server_core" are both
// libs.ktor.server.core.
func catalogAccessor(alias string) string {
	return strings.NewReplacer("-", ".", "_", ".").Replace(strings.ToLower(alias))
}

var (
	dotnetFramework = regexp.MustCompile(`<TargetFrameworks?>\s*net(?:coreapp)?(\d+(?:\.\d+)?)`)
	dotnetPackage   = regexp.MustCompile(`<PackageReference\s+Include="([^"]+)"(?:\s+Version="([^"]+)")?`)
)

// csproj reads a .NET project file: the target framework (ASP.NET Core's too for a web project), the NuGet packages,
// and the exact versions NuGet resolved for the products they name (nugetResolved: an extension package's own version,
// "AutoMapper.Extensions.Microsoft.DependencyInjection" 8.1, is no AutoMapper version; AutoMapper 10.1 is resolved).
// A test project's packages are for development only.
func csproj(path, relative string) []Term {
	content := readFile(path)
	terms := []Term{{Name: "C#", File: relative}, {Name: ".NET", File: relative}}

	if match := dotnetFramework.FindStringSubmatch(content); match != nil {
		terms[1].Version = match[1]
	}

	if strings.Contains(content, `Sdk="Microsoft.NET.Sdk.Web"`) {
		terms = append(terms, Term{Name: "ASP.NET Core", Version: terms[1].Version, File: relative})
	}

	test := strings.Contains(strings.ToLower(filepath.Base(path)), "test") || strings.Contains(content, "<IsTestProject>true") ||
		strings.Contains(content, `Include="Microsoft.NET.Test.Sdk"`)
	resolved := nugetResolved(path)
	names := map[string]bool{}

	for _, match := range dotnetPackage.FindAllStringSubmatch(content, -1) {
		lower := strings.ToLower(match[1])
		dev := test || strings.Contains(lower, "test") || strings.Contains(lower, "xunit") || strings.Contains(lower, "nunit")
		term := Term{Name: displayName("nuget", lower), Package: lower, Version: versionOf(match[2]), File: relative, Dev: dev}
		names[term.Name] = term.Dev
		terms = append(terms, withAlsoNames(term)...)
	}

	// The product's own package as NuGet resolved it, when the project names the product by another of its packages.
	for _, pkg := range sortedKeys(knownNames["nuget"]) {
		name := knownNames["nuget"][pkg]

		if dev, ok := names[name]; ok && !strings.HasSuffix(pkg, "*") && resolved[pkg] != "" {
			terms = append(terms, Term{Name: name, Package: pkg, Version: resolved[pkg], File: relative, Dev: dev})
		}
	}

	return terms
}

// nugetResolved are the package versions NuGet resolved for a project file, by lower-case name: from its lock file
// packages.lock.json, else from the restore's obj/project.assets.json; none before a restore.
func nugetResolved(path string) map[string]string {
	resolved := map[string]string{}
	var lock struct {
		Dependencies map[string]map[string]struct {
			Resolved string `json:"resolved"`
		} `json:"dependencies"`
	}

	if json.Unmarshal([]byte(readFile(sibling(path, "packages.lock.json"))), &lock) == nil {
		for _, framework := range lock.Dependencies {
			for name, item := range framework {
				resolved[strings.ToLower(name)] = item.Resolved
			}
		}
	}

	var assets struct {
		Libraries map[string]struct {
			Type string `json:"type"`
		} `json:"libraries"`
	}

	if len(resolved) == 0 && json.Unmarshal([]byte(readFile(filepath.Join(filepath.Dir(path), "obj", "project.assets.json"))), &assets) == nil {
		for key, library := range assets.Libraries {
			if name, version, ok := strings.Cut(key, "/"); ok && library.Type == "package" {
				resolved[strings.ToLower(name)] = version
			}
		}
	}

	return resolved
}

// cargo reads Cargo.toml: the dependencies, the dev-dependencies, with the exact versions of Cargo.lock.
func cargo(path, relative string) []Term {
	sections := tomlSections(readFile(path))
	terms := []Term{{Name: "Rust", File: relative}, {Name: "Cargo", File: relative, Dev: true}}
	locked := cargoLocked(path)

	cargoSections := map[string]bool{"dependencies": false, "dev-dependencies": true, "build-dependencies": true}

	for _, section := range sortedKeys(cargoSections) {
		dev := cargoSections[section]

		for _, match := range tomlKeyValue.FindAllStringSubmatch(sections[section], -1) {
			lower := strings.ToLower(match[1])
			version := lockedVersion(locked[lower], versionOf(match[2]))

			// Not through addOns: "mysql", "postgres" and "redis" are also Docker images, whose tags are the products'.
			if cargoClients[lower] {
				version = ""
			}

			terms = append(terms, Term{Name: displayName("cargo", lower), Package: lower, Version: version, File: relative, Dev: dev})
		}
	}

	return terms
}

// cargoClients are crates named after a product they talk to or a format, whose versions are their own (mysql 28 is no
// MySQL 28).
var cargoClients = map[string]bool{
	"serde_json": true, "mysql": true, "mysql_async": true, "rusqlite": true, "postgres": true, "tokio-postgres": true,
	"redis": true,
}

var cargoLockPackage = regexp.MustCompile(`(?m)^\[\[package\]\]\s*\nname\s*=\s*"([^"]+)"\s*\nversion\s*=\s*"([^"]+)"`)

// cargoLocked are the versions Cargo.lock pins per crate (a crate may be there in several versions); the lock beside
// Cargo.toml, else a workspace's one folder up.
func cargoLocked(path string) map[string][]string {
	content := readFile(sibling(path, "Cargo.lock"))

	if content == "" {
		content = readFile(filepath.Join(filepath.Dir(filepath.Dir(path)), "Cargo.lock"))
	}

	locked := map[string][]string{}

	for _, match := range cargoLockPackage.FindAllStringSubmatch(content, -1) {
		name := strings.ToLower(match[1])
		locked[name] = append(locked[name], match[2])
	}

	return locked
}

// lockedVersion is the locked version the constraint asks for ("1" → "1.0.228"): the first one starting with it, the
// only one when there is one, else the constraint's own.
func lockedVersion(versions []string, constraint string) string {
	for _, version := range versions {
		if constraint == "" || version == constraint || strings.HasPrefix(version, constraint+".") {
			return version
		}
	}

	if len(versions) == 1 && constraint == "" {
		return versions[0]
	}

	return constraint
}
