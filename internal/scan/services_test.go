package scan

import (
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// described is a scan's terms, one text each: "Name version", with " (dev)" for a development term.
func described(t *testing.T, root string) string {
	t.Helper()
	var all []string

	for _, term := range byName(t, root) {
		text := strings.TrimSpace(term.Name + " " + term.Version)

		if term.Dev {
			text += " (dev)"
		}

		all = append(all, text)
	}

	sort.Strings(all)

	return strings.Join(all, ", ")
}

// Small services built like real ones, each with the whole list a scan should give: what is missing shows as well as
// what is wrong.
func TestTheWholeListOfAService(t *testing.T) {
	container := `{"app": {"imageName": "cosyses/ubuntu", "imageTag": "26.04"}}`
	workflow := "on: push\n"

	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"a Kotlin service reading Parquet files": {map[string]string{
			"settings.gradle.kts": `rootProject.name = "feeds"`,
			"build.gradle.kts": `plugins { alias(libs.plugins.ktor) }
kotlin { jvmToolchain(25) }
dependencies {
    implementation(libs.jooq)
    implementation(variantOf(libs.duckdb.jdbc) { classifier("linux_amd64") })
    testImplementation(platform(libs.junit.bom))
}`,
			"gradle/libs.versions.toml": `[versions]
duckdb = "2.0.1.0"
[libraries]
jooq = { module = "org.jooq:jooq", version = "3.21.10" }
duckdb-jdbc = { module = "org.duckdb:duckdb_jdbc", version.ref = "duckdb" }
junit-bom = { module = "org.junit:junit-bom", version = "6.1.3" }
[plugins]
ktor = { id = "io.ktor.plugin", version = "3.6.2" }`,
			"ads.json": container,
		}, "Anodosys (dev), DuckDB 2.0.1.0, Gradle (dev), JUnit 6.1.3 (dev), Java 25, Kotlin, Ktor 3.6.2, Ubuntu 26.04 (dev), jOOQ 3.21.10"},
		"a Rust service with a few Python helpers": {map[string]string{
			"Cargo.toml":  "[package]\nname = \"matcher\"\n[dependencies]\naxum = \"0.8.9\"\n",
			"src/main.rs": "", "src/lib.rs": "", "src/score.rs": "",
			"docker/install.sh":              "#!/bin/bash\ncosyses Rust 1.100\n",
			".github/workflows/deploy.yml":   workflow,
			".github/scripts/write-env.py":   "import os\n",
			"tests/fixed-set/cut.py":         "import json\n",
			"tests/fixed-set/make-input.py":  "import json\n",
			"tests/fixed-set/expected.jsonl": "",
		}, "Axum 0.8.9, Cargo (dev), GitHub Actions (dev), Python (dev), Rust 1.100"},
		"a Python service keeping its data in SQLite": {map[string]string{
			"requirements.txt": "fastapi==0.165.2\n",
			"app/main.py":      "from fastapi import FastAPI\n", "app/store.py": "import json\nimport sqlite3\n", "app/text.py": "",
		}, "FastAPI 0.165.2, Python, SQLite"},
		"a service with PostgreSQL's vectors": {map[string]string{
			"compose.yml": "services:\n  database:\n    image: pgvector/pgvector:pg18\n",
		}, "Docker, Docker Compose, PostgreSQL 18, pgvector"},
	}

	for name, service := range cases {
		if got := described(t, write(t, service.files)); got != service.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, service.want)
		}
	}
}

func TestWhatGitIgnoresIsNotTheProjectsExceptItsSetup(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	files := map[string]string{
		".gitignore":                   "/local/\n/reports/\n.claude/\n.ddev/\n/ads.json\n",
		"local/page/index.html":        `<script src="https://code.jquery.com/jquery-3.7.1.min.js"></script>`,
		"local/copy/package.json":      `{"dependencies": {"react": "^19.0.0"}}`,
		"local/copy/.husky/pre-commit": "",
		"local/tools/a.php":            "", "local/tools/b.php": "", "local/tools/c.php": "",
		"reports/package.json":        `{"dependencies": {"vue": "^3.0.0"}}`,
		".claude/settings.local.json": "{}",
		".ddev/config.yaml":           "name: shop\ntype: php\nphp_version: \"8.4\"\n",
		"ads.json":                    `{"app": {"imageName": "cosyses/ubuntu", "imageTag": "26.04"}}`,
		"requirements.txt":            "flask==3.1.0\n",
	}
	root := write(t, files)

	// Without a repository nothing is ignored.
	if _, ok := byName(t, root)["React"]; !ok {
		t.Error("outside a repository the copy should have been read")
	}

	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, output)
	}

	found := byName(t, root)

	for _, name := range []string{"jQuery", "React", "Vue.js", "Husky", "npm"} {
		if term, ok := found[name]; ok {
			t.Errorf("read from an ignored folder: %+v", term)
		}
	}

	// A file not committed yet is the project's.
	for _, name := range []string{"Flask", "Claude Code", "DDEV", "Anodosys"} {
		if _, ok := found[name]; !ok {
			t.Errorf("%s is missing", name)
		}
	}

	expect(t, found, "PHP", "8.4", true)

	// An ignored folder somebody names is meant.
	if _, ok := byName(t, filepath.Join(root, "local", "copy"))["React"]; !ok {
		t.Error("the named folder was left out as ignored")
	}
}

func TestWorkflowsOfARepositoryInASubFolder(t *testing.T) {
	found := byName(t, write(t, map[string]string{"app/.github/workflows/check.yml": "on: push\n", "workflows/other.yml": ""}))
	expect(t, found, "GitHub Actions", "", true)

	if _, ok := byName(t, write(t, map[string]string{"workflows/other.yml": ""}))["GitHub Actions"]; ok {
		t.Error("a folder named workflows is not GitHub's")
	}
}

func TestAnExtensionsImageGivesItsVersionAndPostgreSQLs(t *testing.T) {
	for reference, want := range map[string][2]string{
		"pgvector/pgvector:pg18": {"", "18"}, "docker.io/pgvector/pgvector:0.8.1-pg17-trixie": {"0.8.1", "17"}, "pgvector/pgvector": {"", ""},
	} {
		terms := imageTerms(reference, "compose.yml")

		if len(terms) != 2 || terms[0].Version != want[0] || terms[1].Version != want[1] {
			t.Errorf("%s: %+v", reference, terms)
		}
	}
}

func TestALanguageOfHelpersOnlyIsADevelopmentTermBesideTheProjectsOwn(t *testing.T) {
	helpers := []string{"tools/a.py", "tools/b.py", "tests/c.py"}

	for name, test := range map[string]struct {
		files []string
		dev   bool
	}{
		"beside Go":         {append([]string{"a.go", "b.go", "c.go"}, helpers...), true},
		"on its own":        {helpers, false},
		"beside Bash only":  {append([]string{"a.sh", "b.sh", "c.sh"}, helpers...), false},
		"with enough of it": {append([]string{"a.go", "b.go", "c.go", "tools/d.py", "tools/e.py", "tools/f.py", "tools/g.py", "tools/h.py", "tools/i.py", "tools/j.py"}, helpers...), false},
	} {
		for _, term := range languages(test.files) {
			if term.Name == "Python" && term.Dev != test.dev {
				t.Errorf("%s: dev %v", name, term.Dev)
			}
		}
	}
}

func TestPythonsOwnSQLiteModule(t *testing.T) {
	for line, want := range map[string]bool{
		"import sqlite3": true, "import json, sqlite3": true, "    from sqlite3 import Row": true, "import sqlite3 as db": true,
		"# import sqlite3": false, "import sqlite3x": false, "print('import sqlite3')": false,
	} {
		_, ok := byName(t, write(t, map[string]string{"a.py": line + "\n"}))["SQLite"]

		if ok != want {
			t.Errorf("%q: %v", line, ok)
		}
	}
}
