package scan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write puts files into a temporary project folder (path → content).
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()

	for path, content := range files {
		full := filepath.Join(root, path)

		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return root
}

// byName is the found terms by name.
func byName(t *testing.T, root string) map[string]Term {
	t.Helper()
	terms, err := Folder(root)

	if err != nil {
		t.Fatal(err)
	}

	found := map[string]Term{}

	for _, term := range terms {
		found[term.Name] = term
	}

	return found
}

func expect(t *testing.T, found map[string]Term, name, version string, dev bool) {
	t.Helper()
	term, ok := found[name]

	if !ok {
		t.Fatalf("%s not found in %v", name, found)
	}

	if term.Version != version || term.Dev != dev {
		t.Errorf("%s: got version %q dev %v, want %q %v", name, term.Version, term.Dev, version, dev)
	}
}

func TestComposerWithItsLockedVersions(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"php": "^8.3", "ext-json": "*", "laravel/framework": "^13.0", "guzzlehttp/guzzle": "^7.8"},
			"require-dev": {"phpunit/phpunit": "^11.0"}}`,
		"composer.lock": `{"packages": [{"name": "laravel/framework", "version": "v13.35.1"}], "packages-dev": [{"name": "phpunit/phpunit", "version": "11.5.2"}]}`,
	}))

	expect(t, found, "PHP", "8.3", false)
	// The lock's exact version, the manifest's when the lock has none.
	expect(t, found, "Laravel", "13.35.1", false)
	expect(t, found, "Guzzle", "7.8", false)
	expect(t, found, "PHPUnit", "11.5.2", true)
	expect(t, found, "PHP Composer", "", true)

	if _, ok := found["ext-json"]; ok {
		t.Error("a PHP extension is no term of its own")
	}

	if found["Laravel"].Package != "laravel/framework" || found["Laravel"].File != "composer.json" {
		t.Errorf("Laravel: %+v", found["Laravel"])
	}
}

func TestComposerLeavesOutTheProjectsOwnPackagesAndNamesPluginsByTheirLabel(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"acme/header": "*", "plugins.example.com/fancypayments": "^2.0", "plugins.example.com/plainplugin": "^1.0",
			"symfony/flex": "^2.4", "shopware/core": "~6.6"}}`,
		"composer.lock": `{"packages": [
			{"name": "acme/header", "version": "1.0.0", "dist": {"type": "path", "url": "custom/plugins/Header"}},
			{"name": "plugins.example.com/fancypayments", "version": "2.3.0", "dist": {"type": "zip"},
				"extra": {"label": {"de-DE": "Schicke Zahlungen", "en-GB": "Fancy Payments"}}},
			{"name": "plugins.example.com/plainplugin", "version": "1.1.0", "extra": {"label": "Plain Plugin"}},
			{"name": "symfony/flex", "version": "v2.4.7"},
			{"name": "shopware/core", "version": "v6.6.10.2", "extra": {"label": {"en-GB": "Core"}}}]}`,
	}))

	if _, ok := found["header"]; ok {
		t.Error("a package of a path repository is the project's own")
	}

	expect(t, found, "Fancy Payments", "2.3.0", false)
	expect(t, found, "Plain Plugin", "1.1.0", false)
	// A known name wins over a label; Symfony Flex's version is not Symfony's.
	expect(t, found, "Shopware", "6.6.10.2", false)
	expect(t, found, "Symfony", "", false)
}

func TestALabelIsCutToTheNameAfterItsDescription(t *testing.T) {
	cases := map[string]string{
		"Detecting the visitor's language with a redirect - LangDetect": "LangDetect",
		"Prices, stock and images for every channel – Channel Sync":     "Channel Sync",
		"Mollie - Payments":                       "Mollie - Payments",
		"A label without a dash":                  "A label without a dash",
		"Uploads for products and orders - ":      "Uploads for products and orders - ",
		"Media for products and orders - A B C D": "Media for products and orders - A B C D",
	}

	for label, want := range cases {
		if got := shortLabel(label); got != want {
			t.Errorf("%q: %q, want %q", label, got, want)
		}
	}
}

func TestNpmWithPackageLockAndEngines(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"package.json": `{"dependencies": {"react": "^18.2.0", "@angular/core": "~17.0.0"}, "devDependencies": {"vite": "^5.0.0", "@vue/compiler-sfc": "3"},
			"engines": {"node": ">=20"}}`,
		"package-lock.json": `{"packages": {"": {}, "node_modules/react": {"version": "18.3.1"}, "node_modules/vite/node_modules/esbuild": {"version": "0.1"}}}`,
	}))

	expect(t, found, "React", "18.3.1", false)
	expect(t, found, "Angular", "17.0.0", false)
	expect(t, found, "Vite", "5.0.0", true)
	expect(t, found, "vue", "3", true)
	expect(t, found, "Node.js", "20", false)
	expect(t, found, "npm", "", true)
}

func TestDockerComposeImagesAndToolFiles(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"Dockerfile":                  "FROM --platform=linux/amd64 php:8.3-fpm-alpine AS base\nFROM node:20 AS assets\nFROM ${BASE}",
		"docker-compose.yml":          "services:\n  db:\n    image: mysql:8.4\n  cache:\n    image: 'docker.io/library/redis:7.2-alpine'\n  search:\n    image: opensearchproject/opensearch:2.11.0\n",
		".github/workflows/check.yml": "on: push",
		"phpstan.neon.dist":           "",
		"tailwind.config.js":          "",
		".git/HEAD":                   "ref: refs/heads/master",
		"node_modules/x/package.json": `{"dependencies": {"left-pad": "1"}}`,
	}))

	expect(t, found, "PHP", "8.3", false)
	expect(t, found, "Node.js", "20", false)
	expect(t, found, "MySQL", "8.4", false)
	expect(t, found, "Redis", "7.2", false)
	expect(t, found, "OpenSearch", "2.11.0", false)
	expect(t, found, "Docker", "", false)
	expect(t, found, "Docker Compose", "", false)
	expect(t, found, "GitHub Actions", "", true)
	expect(t, found, "PHPStan", "", true)
	expect(t, found, "Tailwind CSS", "", false)
	expect(t, found, "Git", "", true)

	// Dependencies' own folders are not searched.
	if _, ok := found["left-pad"]; ok {
		t.Error("node_modules was searched")
	}
}

func TestOtherEcosystems(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"go.mod":           "module example.com/x\n\ngo 1.22\n\nrequire (\n\tgithub.com/gin-gonic/gin v1.9.1\n\tgolang.org/x/text v0.14.0 // indirect\n)\n",
		"requirements.txt": "# web\nDjango==5.0.1\nrequests>=2.31\n-r other.txt\n",
		"pyproject.toml":   "[project]\nrequires-python = \">=3.11\"\ndependencies = [\"fastapi>=0.110\", \"pydantic\"]\n",
		"Gemfile":          "ruby '3.3.0'\ngem 'rails', '~> 7.1'\n",
		"Gemfile.lock":     "GEM\n  specs:\n    rails (7.1.3)\n",
		"pom.xml":          "<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.2.1</version></parent><properties><java.version>21</java.version></properties><dependencies><dependency><groupId>org.junit.jupiter</groupId><artifactId>junit-jupiter</artifactId><scope>test</scope></dependency></dependencies></project>",
		"api/api.csproj":   `<Project><PropertyGroup><TargetFramework>net8.0</TargetFramework></PropertyGroup><ItemGroup><PackageReference Include="Microsoft.EntityFrameworkCore" Version="8.0.1" /></ItemGroup></Project>`,
		"Cargo.toml":       "[package]\nname = \"x\"\n\n[dependencies]\ntokio = { version = \"1.35\", features = [\"full\"] }\n\n[dev-dependencies]\nmockall = \"0.12\"\n",
	}))

	expect(t, found, "Go", "1.22", false)
	expect(t, found, "Gin", "1.9.1", false)
	expect(t, found, "Django", "5.0.1", false)
	expect(t, found, "FastAPI", "0.110", false)
	expect(t, found, "Python", "3.11", false)
	expect(t, found, "Ruby on Rails", "7.1.3", false)
	expect(t, found, "Ruby", "3.3.0", false)
	expect(t, found, "Spring Boot", "3.2.1", false)
	expect(t, found, "Java", "21", false)
	expect(t, found, "JUnit", "", true)
	expect(t, found, ".NET", "8.0", false)
	expect(t, found, "Entity Framework Core", "8.0.1", false)
	expect(t, found, "Tokio", "1.35", false)
	expect(t, found, "mockall", "0.12", true)

	if _, ok := found["text"]; ok {
		t.Error("an indirect Go module was sent")
	}
}

func TestLanguagesNeedSomeFilesAndATermIsDevOnlyWhenEveryFileSaysSo(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"src/a.php": "", "src/b.php": "", "src/c.php": "", "resources/views/x.blade.php": "", "tools/one.py": "",
		"package.json":      `{"devDependencies": {"typescript": "^5.4.0"}}`,
		"site/package.json": `{"dependencies": {"typescript": "^5.4.0"}}`,
	}))

	expect(t, found, "PHP", "", false)

	if _, ok := found["Python"]; ok {
		t.Error("one Python file makes no language of the project")
	}

	if _, ok := found["Blade"]; ok {
		t.Error("one Blade file makes no language of the project")
	}

	expect(t, found, "TypeScript", "5.4.0", false)
}

func TestFallbackNames(t *testing.T) {
	cases := map[string]string{
		"guzzlehttp/guzzle":       "guzzle",
		"laravel-lang/core":       "laravel-lang",
		"@vue/compiler-sfc":       "vue",
		"@tailwindcss/vite":       "tailwindcss",
		"@angular-devkit/core":    "angular-devkit",
		"github.com/jackc/pgx/v5": "pgx",
		"org.slf4j:slf4j-api":     "slf4j-api",
		"leftpad":                 "leftpad",
	}

	for pkg, want := range cases {
		if got := fallbackName(pkg); got != want {
			t.Errorf("fallbackName(%q) = %q, want %q", pkg, got, want)
		}
	}

	if got := displayName("maven", "org.springframework.boot:spring-boot-starter-web"); got != "Spring Boot" {
		t.Errorf("the longest prefix wins: got %q", got)
	}
}

func TestPHPExtensionsAndPackagesThatBringAnotherProduct(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"ext-pdo_odbc": "*", "ext-json": "*", "league/flysystem-sftp-v3": "^3.36"},
			"require-dev": {"ext-xdebug": "*"}}`,
	}))

	expect(t, found, "ODBC", "", false)
	expect(t, found, "Xdebug", "", true)
	expect(t, found, "Flysystem", "", false)
	expect(t, found, "SFTP", "", false)

	if _, ok := found["json"]; ok {
		t.Error("an extension that names no product is no term")
	}
}

// An indirect package counts when the project's own code imports it and it has a known name: Guzzle and Monolog
// come by way of other packages, a package nobody imports or without a known name does not count.
func TestIndirectPackagesTheOwnCodeImports(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"vin-sw/shopware-sdk": "^2.0"}, "autoload": {"psr-4": {"App\\": "src/"}},
			"autoload-dev": {"psr-4": {"App\\Tests\\": "tests/", "Bundle\\Tests\\": "src/Bundle/tests"}}}`,
		"composer.lock": `{"packages": [
			{"name": "vin-sw/shopware-sdk", "version": "2.4.0", "autoload": {"psr-4": {"Vin\\ShopwareSdk\\": "src/"}}},
			{"name": "guzzlehttp/guzzle", "version": "7.10.0", "autoload": {"psr-4": {"GuzzleHttp\\": "src/"}}},
			{"name": "guzzlehttp/psr7", "version": "2.8.0", "autoload": {"psr-4": {"GuzzleHttp\\Psr7\\": "src/"}}},
			{"name": "monolog/monolog", "version": "3.9.0", "autoload": {"psr-4": {"Monolog\\": "src/Monolog"}}},
			{"name": "psr/http-client", "version": "1.0.3", "autoload": {"psr-4": {"Psr\\Http\\Client\\": "src/"}}},
			{"name": "psr/cache", "version": "3.0.0", "autoload": {"psr-4": {"Psr\\Cache\\": "src/"}}},
			{"name": "webmozart/assert", "version": "1.11.0", "autoload": {"psr-4": {"Webmozart\\Assert\\": "src/"}}},
			{"name": "symfony/redis-messenger", "version": "7.4.0", "autoload": {"psr-4": {"Symfony\\Component\\Messenger\\Bridge\\Redis\\": ""}}}]}`,
		"src/Client.php":                 "<?php\nnamespace App;\n\nuse GuzzleHttp\\Exception\\RequestException;\nuse Psr\\Http\\Client\\{ClientInterface, ClientExceptionInterface};\nuse Webmozart\\Assert\\Assert;\n",
		"src/Bundle/tests/CacheTest.php": "<?php\nuse Psr\\Cache\\CacheItemPoolInterface;\n",
		"tests/LoggerTest.php":           "<?php\nuse Monolog\\Logger;\n",
		"vendor/x/y.php":                 "<?php\nuse Symfony\\Component\\Messenger\\Bridge\\Redis\\Transport;\n",
	}))

	expect(t, found, "Shopware Admin API", "", false)
	expect(t, found, "Guzzle", "7.10.0", false)
	expect(t, found, "PSR-18", "", false)
	// Imported only by tests: development only, also inside src/ when autoload-dev names that folder.
	expect(t, found, "Monolog", "3.9.0", true)
	expect(t, found, "PSR-6", "", true)

	if found["Guzzle"].File != "src/Client.php" || found["Guzzle"].Package != "guzzlehttp/guzzle" {
		t.Errorf("Guzzle: %+v", found["Guzzle"])
	}

	if _, ok := found["assert"]; ok {
		t.Error("an indirect package without a known name was sent")
	}

	if _, ok := found["Redis"]; ok {
		t.Error("an import in vendor/ is no import of the project's own code")
	}
}

func TestDDEVTheJustfileAndCDNs(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		".ddev/config.yaml": "name: shop\ntype: symfony\nphp_version: \"8.3\"\nwebserver_type: nginx-fpm\nxdebug_enabled: false\n" +
			"database:\n    type: mariadb\n    version: \"11.8\"\nomit_containers: []\nnodejs_version: \"22\"\n",
		"justfile":                     "startx:\n    ddev start && ddev xdebug on\n",
		"templates/summary.html.twig":  `<script src="https://cdn.jsdelivr.net/npm/chart.js@4.5.1/dist/chart.umd.min.js"></script><script src="https://cdn.tailwindcss.com"></script>`,
		"templates/base.html.twig":     `<link href="https://unpkg.com/@fortawesome/fontawesome-free@6.5.0/css/all.css"><script src="//cdnjs.cloudflare.com/ajax/libs/alpinejs/3.14.1/cdn.min.js"></script><script src="https://cdn.jsdelivr.net/npm/{{ lib }}"></script>`,
		"templates/checkout.html.twig": `<script src="https://js.stripe.com/v3/"></script>`,
	}))

	expect(t, found, "DDEV", "", true)
	expect(t, found, "PHP", "8.3", true)
	expect(t, found, "Node.js", "22", true)
	expect(t, found, "nginx", "", true)
	expect(t, found, "PHP-FPM", "", true)
	expect(t, found, "MariaDB", "11.8", true)
	expect(t, found, "justfile", "", true)
	// Switched off in DDEV, but the justfile switches it on.
	expect(t, found, "Xdebug", "", true)
	expect(t, found, "Chart.js", "4.5.1", false)
	expect(t, found, "Tailwind CSS", "", false)
	expect(t, found, "Font Awesome", "", false)
	expect(t, found, "Alpine.js", "3.14.1", false)
	expect(t, found, "Stripe", "", false)

	if found["Chart.js"].File != "templates/summary.html.twig" {
		t.Errorf("Chart.js: %+v", found["Chart.js"])
	}

	for name := range found {
		if strings.Contains(name, "{") {
			t.Errorf("a template expression became a term: %q", name)
		}
	}
}

func TestCargoLockAndDatabaseClients(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"Cargo.toml": "[package]\nname = \"x\"\n\n[dependencies]\nserde = { version = \"1\", features = [\"derive\"] }\ntokio = \"1.54\"\nmysql = \"28\"\n",
		"Cargo.lock": "version = 4\n\n[[package]]\nname = \"serde\"\nversion = \"0.9.15\"\n\n[[package]]\nname = \"serde\"\nversion = \"1.0.228\"\n\n" +
			"[[package]]\nname = \"tokio\"\nversion = \"1.54.1\"\n\n[[package]]\nname = \"mysql\"\nversion = \"28.0.4\"\n",
		"compose.yaml":                    "services:\n  db:\n    image: mysql:8.4\n",
		".claude-plugin/marketplace.json": "{}",
	}))

	// The locked version the constraint asks for, of several.
	expect(t, found, "Serde", "1.0.228", false)
	expect(t, found, "Tokio", "1.54.1", false)
	// The crate's version is no MySQL version; the image's is.
	expect(t, found, "MySQL", "8.4", false)
	expect(t, found, "Claude Code", "", false)
}

func TestIndirectSymfonyComponentsDoNotCount(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"laravel/framework": "^13.0"}, "autoload": {"psr-4": {"App\\": "app/"}}}`,
		"composer.lock": `{"packages": [{"name": "laravel/framework", "version": "13.45.0"},
			{"name": "symfony/http-foundation", "version": "8.2.0", "autoload": {"psr-4": {"Symfony\\Component\\HttpFoundation\\": ""}}}]}`,
		"app/Controller.php": "<?php\nuse Symfony\\Component\\HttpFoundation\\Response;\n",
	}))

	if _, ok := found["Symfony"]; ok {
		t.Error("a Laravel project importing a Symfony component became a Symfony project")
	}
}

// The company's own modules are cloned from its Git server; public and commercial packages are kept.
func TestPackagesFromAPrivateGitServerAreTheProjectsOwn(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"magento/product-community-edition": "2.4.8", "acme/module-checkout": "dev-main",
			"acme/theme-base": "^1.2", "vendor/public-tool": "^2.0", "seller/fancy-payments": "^3.0",
			"magento/language-de_de": "*", "magento/module-elasticsearch-8": "*"}}`,
		"composer.lock": `{"packages": [
			{"name": "magento/product-community-edition", "version": "2.4.8", "dist": {"type": "zip", "url": "https://repo.magento.com/a.zip"}},
			{"name": "acme/module-checkout", "version": "dev-main", "source": {"type": "git", "url": "https://git.example.com/scm/shop/module-checkout"}},
			{"name": "acme/theme-base", "version": "1.2.0", "source": {"type": "git", "url": "git@git.example.com:shop/theme-base.git"}},
			{"name": "vendor/public-tool", "version": "2.1.0", "source": {"type": "git", "url": "https://github.com/vendor/public-tool.git"}},
			{"name": "seller/fancy-payments", "version": "3.4.0", "source": {"type": "git", "url": "https://git.seller.example/payments"}, "dist": {"type": "zip", "url": "https://packages.seller.example/payments.zip"}},
			{"name": "magento/language-de_de", "version": "100.4.0", "dist": {"type": "zip", "url": "https://repo.magento.com/de.zip"}},
			{"name": "magento/module-elasticsearch-8", "version": "101.0.0", "dist": {"type": "zip", "url": "https://repo.magento.com/es.zip"}}]}`,
	}))

	for _, own := range []string{"module-checkout", "theme-base"} {
		if _, ok := found[own]; ok {
			t.Errorf("the project's own %s was named as a product", own)
		}
	}

	for _, kept := range []string{"public-tool", "fancy-payments"} {
		if _, ok := found[kept]; !ok {
			t.Errorf("%s is missing: %v", kept, found)
		}
	}

	if found["Magento"].Version != "2.4.8" {
		t.Errorf("Magento's language pack or module gave its version: %+v", found["Magento"])
	}
}

func TestLibrariesCopiedIntoTheWebRootAreNotTheProjects(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"package.json": `{"devDependencies": {"vite": "^7.0.0"}}`,
		"public/assets/plugins/lightbox/package.json": `{"devDependencies": {"grunt": "~0.4.2", "grunt-contrib-uglify": "~0.2.7"}}`,
		"public/assets/plugins/lightbox/Gruntfile.js": "module.exports = function (grunt) {};\n",
		"public/assets/plugins/lightbox/bower.json":   `{"name": "lightbox"}`,
		"public/landing.html":                         `<script src="https://cdn.jsdelivr.net/npm/alpinejs@3.14.1/dist/cdn.min.js"></script>`,
	}))

	for _, copied := range []string{"Grunt", "grunt-contrib-uglify", "Bower", "bower"} {
		if _, ok := found[copied]; ok {
			t.Errorf("the copied library's %s was named", copied)
		}
	}

	if found["Alpine.js"].Version != "3.14.1" {
		t.Errorf("a page's CDN link in the web root was missed: %v", found)
	}

	if _, ok := found["Vite"]; !ok {
		t.Error("the project's own package.json was missed")
	}
}

func TestTheCommandsShellScriptsRun(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"scripts/deploy.sh": "#!/usr/bin/env bash\n# kubectl is not used any more\nif [ -n \"$1\" ]; then docker compose up -d\nfi\n" +
			"ids=$(docker ps -q)\nsudo rsync -a build/ server:/srv\necho \"run terraform apply by hand\"\nterraformer import\n",
		"Makefile":   "dump:\n\t@mysqldump app > dump.sql\n",
		"nginx.conf": "server { listen 80; }\n",
	}))

	for _, want := range []string{"Docker Compose", "Docker", "rsync", "MySQL", "nginx"} {
		if _, ok := found[want]; !ok {
			t.Errorf("%s is missing: %v", want, found)
		}
	}

	for _, unwanted := range []string{"Kubernetes", "Terraform"} {
		if _, ok := found[unwanted]; ok {
			t.Errorf("%s came from a comment, an echo's text or a longer word", unwanted)
		}
	}

	if !found["MySQL"].Dev || found["Docker"].Dev {
		t.Errorf("a Makefile's tools are for development, a script's are not: %+v %+v", found["MySQL"], found["Docker"])
	}
}

func TestBinHoldsScriptsUnlessItIsDotNetOutput(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"bin/deploy.sh":                       "#!/bin/sh\nrsync -a build/ server:/srv\n",
		"api/Api.csproj":                      `<Project Sdk="Microsoft.NET.Sdk"></Project>`,
		"api/bin/Release/net8.0/package.json": `{"dependencies": {"left-pad": "1.3.0"}}`,
		"worker/bin/Debug/tool.sh":            "#!/bin/sh\nkubectl apply -f job.yaml\n",
	}))

	if _, ok := found["rsync"]; !ok {
		t.Errorf("a script in bin was not read: %v", found)
	}

	for _, output := range []string{"left-pad", "Kubernetes"} {
		if _, ok := found[output]; ok {
			t.Errorf("%s came from .NET's build output", output)
		}
	}
}

func TestALabelledPluginGuessesItsProduct(t *testing.T) {
	cases := map[[2]string][]string{
		{"Fancy Payments", "store.example.com/fancypayments"}:              {"Fancy", "fancypayments"},
		{"Visitor Tracking", "acme/tracker"}:                               {"Visitor", "tracker"},
		{"SMTP server configuration per email address", "acme/smtp-conf"}:  {"SMTP", "smtp-conf"},
		{"Checking the language of the visitor", "store.example.com/x"}:    nil,
		{"Shopware 6 Security Plugin", "store.example.com/securityplugin"}: {"securityplugin"},
		{"Tracker", "acme/tracker"}:                                        nil,
	}

	for input, want := range cases {
		if got := labelGuesses(input[0], input[1]); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q, %q: got %q, want %q", input[0], input[1], got, want)
		}
	}

	found := byName(t, write(t, map[string]string{
		"composer.json": `{"require": {"store.example.com/fancypayments": "^5.0"}}`,
		"composer.lock": `{"packages": [{"name": "store.example.com/fancypayments", "version": "5.10.0",
			"dist": {"type": "zip"}, "extra": {"label": {"en-GB": "Fancy Payments"}}}]}`,
	}))

	if got := found["Fancy Payments"].Guesses; strings.Join(got, "|") != "Fancy|fancypayments" {
		t.Errorf("the plugin's guesses: %q", got)
	}
}

func TestAMavenBOMPropertiesAndTheProductsExtensionsBring(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"pom.xml": `<project>
	<properties><maven.compiler.release>25</maven.compiler.release><quarkus.platform.version>4.0.2</quarkus.platform.version></properties>
	<dependencyManagement><dependencies><dependency><groupId>io.quarkus.platform</groupId><artifactId>quarkus-bom</artifactId>
		<version>${quarkus.platform.version}</version><type>pom</type><scope>import</scope></dependency></dependencies></dependencyManagement>
	<dependencies>
		<dependency><groupId>io.quarkus</groupId><artifactId>quarkus-hibernate-orm-panache</artifactId></dependency>
		<dependency><groupId>io.quarkus</groupId><artifactId>quarkus-jdbc-postgresql</artifactId></dependency>
		<dependency><groupId>org.postgresql</groupId><artifactId>postgresql</artifactId><version>42.7.8</version></dependency>
		<dependency><groupId>io.quarkus</groupId><artifactId>quarkus-junit</artifactId><scope>test</scope></dependency>
	</dependencies></project>`,
	}))

	expect(t, found, "Java", "25", false)
	expect(t, found, "Quarkus", "4.0.2", false)
	expect(t, found, "Hibernate", "", false)
	expect(t, found, "Panache", "", false)
	// The driver's version (42.7) is not PostgreSQL's.
	expect(t, found, "PostgreSQL", "", false)
	expect(t, found, "JUnit", "", true)

	if _, ok := found["quarkus-bom"]; ok {
		t.Error("the BOM import was named by its artifact")
	}
}

func TestGradleDependenciesNamedThroughTheVersionCatalog(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"settings.gradle.kts": `rootProject.name = "shop"`,
		"gradle/libs.versions.toml": `[versions]
kotlin = "2.5.0"
ktor = "3.6.2"
jooq = { strictly = "3.21.10" }

[libraries]
ktor-server-netty = { module = "io.ktor:ktor-server-netty", version.ref = "ktor" }
ktor_server_test_host = { group = "io.ktor", name = "ktor-server-test-host", version.ref = "ktor" }
jooq = { module = "org.jooq:jooq", version.ref = "jooq" }
jsoup = "org.jsoup:jsoup:1.24.1"
serialization-json = { module = "org.jetbrains.kotlinx:kotlinx-serialization-json", version = "1.13.0" }
unused = "com.example:unused:1.0"

[bundles]
database = ["jooq"]

[plugins]
kotlin-jvm = { id = "org.jetbrains.kotlin.jvm", version.ref = "kotlin" }
kotlin-serialization = { id = "org.jetbrains.kotlin.plugin.serialization", version.ref = "kotlin" }
`,
		"server/build.gradle.kts": `plugins {
    alias(libs.plugins.kotlin.jvm)
    alias(libs.plugins.kotlin.serialization)
}

kotlin {
    jvmToolchain(25)
}

dependencies {
    implementation(libs.ktor.server.netty)
    implementation(libs.bundles.database)
    implementation(libs.jsoup)
    implementation(libs.serialization.json)
    testImplementation(libs.ktor.server.test.host)
}`,
	}))

	expect(t, found, "Kotlin", "2.5.0", false)
	expect(t, found, "Java", "25", false)
	expect(t, found, "Ktor", "3.6.2", false)
	expect(t, found, "Netty", "", false)
	expect(t, found, "jOOQ", "3.21.10", false)
	expect(t, found, "jsoup", "1.24.1", false)
	// The compiler plugin carries Kotlin's version, the library its own.
	expect(t, found, "kotlinx.serialization", "1.13.0", false)

	if _, ok := found["unused"]; ok {
		t.Error("a catalog library no build file uses was named")
	}
}

func TestAnAnodosysConfigurationGivesItsServicesAndImages(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{
	"require": ["{{{web}}}/framework/laravel/13.5.json", "{{{web}}}/fpm/8.4.json", "{{{dev}}}/database/postgresql/18.json"],
	"extensions": {"web": "^1.0"},
	"shop": {"imageName": "cosyses/ubuntu", "imageTag": "26.04"}
}`,
		"site/ads.json": `{"slots": [{"id": "top", "size": "728x90"}]}`,
	}))

	expect(t, found, "Anodosys", "", true)
	expect(t, found, "PostgreSQL", "18", true)

	if url := found["Anodosys"].URL; url != "https://www.anodosys.app" {
		t.Errorf("Anodosys's homepage: %q", url)
	}
	expect(t, found, "PHP", "8.4", true)
	expect(t, found, "PHP-FPM", "8.4", true)
	expect(t, found, "Ubuntu", "26.04", true)

	if _, ok := found["Laravel"]; ok {
		t.Error("a framework's version was taken from the development containers")
	}
}

func TestAMagnoliaProjectGivesMagnoliaWithItsBundlesVersionNotItsOwnModules(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{"require": ["{{{cms}}}/magnolia/development.json", "{{{cms}}}/magnolia/6.3.json"], "extensions": {"cms": "^1.2"}}`,
		"java/pom.xml": `<project>
  <groupId>com.example.site</groupId>
  <artifactId>site</artifactId>
  <version>1.0-SNAPSHOT</version>
  <properties><magnolia.version>6.3.30</magnolia.version><maven.compiler.release>17</maven.compiler.release></properties>
  <modules><module>site-module</module></modules>
  <dependencyManagement><dependencies><dependency>
    <groupId>info.magnolia.bundle</groupId><artifactId>magnolia-bundle-parent</artifactId>
    <version>${magnolia.version}</version><type>pom</type><scope>import</scope>
  </dependency></dependencies></dependencyManagement>
</project>`,
		"java/site-module/pom.xml": `<project>
  <parent><groupId>com.example.site</groupId><artifactId>site</artifactId><version>1.0-SNAPSHOT</version></parent>
  <artifactId>site-module</artifactId>
  <dependencies>
    <dependency><groupId>info.magnolia</groupId><artifactId>magnolia-core</artifactId><scope>provided</scope></dependency>
    <dependency><groupId>info.magnolia.ui</groupId><artifactId>magnolia-ui-framework</artifactId><version>6.3.5</version></dependency>
    <dependency><groupId>com.example.site</groupId><artifactId>site-common</artifactId><version>1.0-SNAPSHOT</version></dependency>
  </dependencies>
</project>`,
		"light-modules/site-lm/templates/pages/main.ftl":        "<html>[@cms.area name=\"main\"/]</html>",
		"light-modules/site-lm/templates/components/text.ftl":   "${content.text!}",
		"light-modules/site-lm/templates/components/teaser.ftl": "${content.title!}",
	}))

	expect(t, found, "Magnolia", "6.3.30", false)
	expect(t, found, "Java", "17", false)
	expect(t, found, "FreeMarker", "", false)
	expect(t, found, "Magnolia light modules", "", false)

	for _, own := range []string{"site", "site-module", "site-common"} {
		if term, ok := found[own]; ok {
			t.Errorf("the project's own module was taken for a product: %+v", term)
		}
	}
}

func TestAnAnodosysSetupWithoutExtensionsGivesWhatItsContainersInstallWithCosyses(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{
	"system": {"serverNames": ["database", "app"]},
	"database": {"imageName": "cosyses/ubuntu", "imageTag": "20.04",
		"containerInstall": "cosyses SQLServer 2019 --saPassword Secret.1 && cosyses --applicationName SQLServer --applicationScript create-database.sh"},
	"app": {"imageName": "cosyses/ubuntu", "imageTag": "20.04", "containerInstall": ["cosyses DotNet 5.0", "cosyses Node.js 14.21", "cosyses Redis 6.0 --bindAddress 0.0.0.0"]}
}`,
	}))

	expect(t, found, "Anodosys", "", true)
	expect(t, found, "Microsoft SQL Server", "2019", true)
	expect(t, found, ".NET", "5.0", true)
	expect(t, found, "Node.js", "14.21", true)
	expect(t, found, "Redis", "6.0", true)
	expect(t, found, "Ubuntu", "20.04", true)

	if quote := found["Anodosys"].Quote; !strings.HasPrefix(quote, `"system": {"serverNames"`) {
		t.Errorf("Anodosys's quote: %q", quote)
	}

	for _, term := range found {
		if strings.Contains(term.Quote, "Secret") || strings.EqualFold(term.Name, "Cosyses") {
			t.Errorf("a password was quoted or Cosyses taken for a product: %+v", term)
		}
	}
}

func TestAnAnodosysContainerGivesWhatAnApplicationsScriptInstallsAndTheModelFamilyItDownloads(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{
	"system": {"serverNames": ["database", "llm", "login"]},
	"database": {"imageName": "cosyses/ubuntu", "imageTag": "22.04",
		"containerInstall": "cosyses PostgreSQL 17 --bindAddress 0.0.0.0 && cosyses PostgreSQL 17 pgvector.sh"},
	"llm": {"imageName": "cosyses/ubuntu", "imageTag": "26.04",
		"containerInstall": "cosyses llama.cpp 1.1 && cosyses llama.cpp 1.1 server.sh --huggingFaceModel Qwen/Qwen3-4B-GGUF:Q4_K_M"},
	"login": {"imageName": "cosyses/ubuntu", "imageTag": "26.04", "containerInstall": "cosyses Java 25 && cosyses Keycloak 26.8"}
}`,
	}))

	expect(t, found, "PostgreSQL", "17", true)
	expect(t, found, "pgvector", "", true)
	// Cosyses's routine version is no llama.cpp build.
	expect(t, found, "llama.cpp", "", true)
	expect(t, found, "Qwen", "", true)
	expect(t, found, "Keycloak", "26.8", true)
	expect(t, found, "Java", "25", true)
}

func TestASetupScriptGivesWhatItInstallsWithCosysesButNotWhatACommentNames(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{"app": {"imageName": "cosyses/ubuntu", "imageTag": "26.04",
	"containerInstallDockerScript": "{configPath}/docker/install.sh"}}`,
		"docker/install.sh": "#!/bin/bash -e\n# Once: cosyses Redis 7.0\ncosyses Python 3.14\npython3 -m venv /opt/venv\n",
		"manage.py":         "print('hello')\n",
	}))

	expect(t, found, "Python", "3.14", false)

	if _, ok := found["Redis"]; ok {
		t.Errorf("a Cosyses call in a comment was taken: %+v", found["Redis"])
	}
}

func TestQuarkussLangChain4jExtensionGivesLangChain4jAndTheAPIItTalksToWithoutItsOwnVersion(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"pom.xml": `<project><groupId>app.contracts</groupId><artifactId>contracts</artifactId>
  <dependencies>
    <dependency><groupId>io.quarkiverse.langchain4j</groupId><artifactId>quarkus-langchain4j-openai</artifactId><version>1.4.0</version></dependency>
    <dependency><groupId>io.quarkus</groupId><artifactId>quarkus-hibernate-validator</artifactId></dependency>
    <dependency><groupId>org.apache.pdfbox</groupId><artifactId>pdfbox</artifactId><version>3.0.8</version></dependency>
  </dependencies>
</project>`,
	}))

	expect(t, found, "LangChain4j", "", false)
	expect(t, found, "OpenAI API", "", false)
	expect(t, found, "Hibernate Validator", "", false)
	expect(t, found, "Apache PDFBox", "3.0.8", false)
}

func TestADotNetProjectGivesASPNETCoreTheResolvedVersionsAndItsTestPackagesForDevelopment(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"src/Shop.Api/Shop.Api.csproj": `<Project Sdk="Microsoft.NET.Sdk.Web">
  <PropertyGroup><TargetFramework>net5.0</TargetFramework></PropertyGroup>
  <ItemGroup>
    <PackageReference Include="AutoMapper.Extensions.Microsoft.DependencyInjection" Version="8.1.0" />
    <PackageReference Include="Microsoft.EntityFrameworkCore.SqlServer" Version="5.0.2" />
    <PackageReference Include="StackExchange.Redis" Version="2.2.4" />
    <PackageReference Include="Microsoft.Extensions.Hosting.Abstractions" Version="5.0.0" />
    <PackageReference Include="Swashbuckle.AspNetCore" Version="5.6.3" />
    <PackageReference Include="Npgsql.EntityFrameworkCore.PostgreSQL" Version="7.0.1" />
    <PackageReference Include="HarfBuzzSharp.NativeAssets.Linux" Version="2.8.2.3" />
    <PackageReference Include="SkiaSharp.NativeAssets.Linux.NoDependencies" Version="2.88.3" />
    <PackageReference Include="Aspire.StackExchange.Redis" Version="9.0.0" />
    <PackageReference Include="OpenTelemetry.Instrumentation.Http" Version="1.10.0" />
  </ItemGroup>
</Project>`,
		"src/Shop.Api/obj/project.assets.json": `{"libraries": {"AutoMapper/10.1.0": {"type": "package"}, "Npgsql/7.0.1": {"type": "package"},
	"AutoMapper.Extensions.Microsoft.DependencyInjection/8.1.0": {"type": "package"}, "Shop.Domain/1.0.0": {"type": "project"}}}`,
		"tests/Shop.Tests/Shop.Tests.csproj": `<Project Sdk="Microsoft.NET.Sdk">
  <ItemGroup>
    <PackageReference Include="FluentAssertions" Version="5.10.3" />
    <PackageReference Include="Microsoft.NET.Test.Sdk" Version="16.8.3" />
    <PackageReference Include="xunit.runner.visualstudio" Version="2.4.3" />
  </ItemGroup>
</Project>`,
	}))

	expect(t, found, "ASP.NET Core", "5.0", false)
	expect(t, found, "AutoMapper", "10.1.0", false)
	expect(t, found, "Microsoft SQL Server", "", false)
	expect(t, found, "StackExchange.Redis", "2.2.4", false)
	expect(t, found, "Redis", "", false)
	expect(t, found, ".NET", "5.0", false)
	// Swashbuckle's own version is no version of Swagger.
	expect(t, found, "Swagger", "", false)
	// A provider's and a native-asset package's versions are their own; Npgsql's comes from its own package.
	expect(t, found, "Npgsql", "7.0.1", false)
	expect(t, found, "SkiaSharp", "2.88.3", false)
	expect(t, found, "PostgreSQL", "", false)
	// An Aspire integration is Aspire's and brings its client; an instrumentation's version is its own.
	expect(t, found, ".NET Aspire", "9.0.0", false)
	expect(t, found, "OpenTelemetry", "", false)
	expect(t, found, "FluentAssertions", "5.10.3", true)
	expect(t, found, "xUnit.net", "", true)
}

func TestAnAdsFileThatIsNoAnodosysConfigurationGivesNothing(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		"ads.json": `{"slots": [{"id": "top", "size": "728x90"}]}`,
	}))

	if _, ok := found["Anodosys"]; ok {
		t.Error("an advertising file was taken for Anodosys")
	}
}

func TestDDEVWithoutItsDatabase(t *testing.T) {
	found := byName(t, write(t, map[string]string{
		".ddev/config.yaml": "database:\n  type: postgres\n  version: \"16\"\nomit_containers: [db, ddev-ssh-agent]\n",
	}))

	if _, ok := found["PostgreSQL"]; ok {
		t.Error("an omitted database container was named")
	}
}

// Composer packages are named by the product Profilement's catalog knows, not by a bare part of the package name
// ("api-php-client", "extra-bundle").
func TestProductNamesOfComposerPackages(t *testing.T) {
	cases := map[string]string{
		"akeneo/api-php-client":             "Akeneo",
		"vin-sw/shopware-sdk":               "Shopware Admin API",
		"easycorp/easyadmin-bundle":         "EasyAdmin",
		"nelmio/cors-bundle":                "CORS",
		"twig/extra-bundle":                 "Twig",
		"twig/cssinliner-extra":             "Twig",
		"league/flysystem-bundle":           "Flysystem",
		"phpstan/phpstan-doctrine":          "PHPStan",
		"phpstan/extension-installer":       "PHPStan",
		"phpstan/phpdoc-parser":             "PHPDoc",
		"phpdocumentor/reflection-docblock": "PHPDoc",
		"doctrine/orm":                      "Doctrine",
		"doctrine/doctrine-bundle":          "Doctrine",
		"doctrine/dbal":                     "Doctrine DBAL",
		"gedmo/doctrine-extensions":         "Doctrine Extensions",
		"symfony/mailer":                    "Symfony Mailer",
		"symfony/console":                   "Symfony",
		"symfony/monolog-bundle":            "Monolog",
		"symfony/sendgrid-mailer":           "SendGrid",
		"guzzlehttp/promises":               "Guzzle",
		"psr/log":                           "PSR-3",
	}

	for pkg, want := range cases {
		if got := displayName("composer", pkg); got != want {
			t.Errorf("displayName(composer, %q) = %q, want %q", pkg, got, want)
		}
	}
}

// A product's version comes from its own package, never from an add-on or a family member named after it (PHPStan 1.4.3
// from phpstan/extension-installer, Doctrine 2.19 from doctrine/doctrine-bundle).
func TestAnAddOnGivesNoVersionToTheProductItIsNamedAfter(t *testing.T) {
	merged := merge([]Term{
		{Name: "PHPStan", Package: "phpstan/extension-installer", Version: "1.4.3", Dev: true},
		{Name: "PHPStan", Package: "phpstan/phpstan", Version: "2.1.45", Dev: true},
		{Name: "Doctrine", Package: "doctrine/doctrine-bundle", Version: "2.19.1"},
		{Name: "Doctrine", Package: "doctrine/orm", Version: "3.7.3"},
		{Name: "CORS", Package: "nelmio/cors-bundle", Version: "2.6.1"},
		{Name: "Akeneo", Package: "akeneo/api-php-client", Version: "11.4.0"},
		{Name: "Symfony", Package: "symfony/console", Version: "7.4.8"},
		{Name: "guzzle", Package: "guzzlehttp/guzzle", Version: "7.9.2"},
	})
	want := map[string]string{"PHPStan": "2.1.45", "Doctrine": "3.7.3", "CORS": "", "Akeneo": "", "Symfony": "7.4.8", "guzzle": "7.9.2"}

	for _, term := range merged {
		if term.Version != want[term.Name] {
			t.Errorf("%s: version %q, want %q", term.Name, term.Version, want[term.Name])
		}
	}
}
