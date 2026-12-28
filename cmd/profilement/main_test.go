package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/profilement-app/cli/internal/api"
	"github.com/profilement-app/cli/internal/config"
	"github.com/profilement-app/cli/internal/scan"
)

const token = "7|pfm_secret"

// profilement is a fake Profilement: it knows one token, two projects, and keeps the proposals it got.
type profilement struct {
	server    *httptest.Server
	proposals []api.Proposal
	requests  []string
	// catalogVersion is the catalog's ETag (without quotes); lookups are the terms looked up.
	catalogVersion string
	lookups        []api.Asked
	// suggestions are the terms suggested, sources where they came from.
	suggestions []api.Suggestion
	sources     []api.SuggestionSource
	// listQueries are the queries the company's list was read with.
	listQueries []string
}

func newProfilement(t *testing.T) *profilement {
	t.Helper()
	fake := &profilement{catalogVersion: "v1"}
	fake.server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		fake.requests = append(fake.requests, request.Method+" "+request.URL.Path)
		writer.Header().Set("Content-Type", "application/json")

		if request.Header.Get("Authorization") != "Bearer "+token {
			writer.WriteHeader(http.StatusUnauthorized)
			_, _ = writer.Write([]byte(`{"message": "Unauthenticated."}`))

			return
		}

		switch request.URL.Path {
		case "/api/v1/me":
			_, _ = writer.Write([]byte(`{"code": "anna", "name": "Anna Example", "company": {"code": "acme", "name": "Acme"}}`))
		case "/api/v1/projects":
			_, _ = writer.Write([]byte(`{"projects": [
				{"code": "portal", "name": "Portal", "customer": {"code": "acme", "name": "Acme"}, "starts_on": "2026-01-01", "ends_on": null},
				{"code": "shop", "name": "Shop", "customer": {"code": "globex", "name": "Globex"}, "starts_on": null, "ends_on": null}]}`))
		case "/api/v1/project-imports":
			var proposal api.Proposal
			body, _ := io.ReadAll(request.Body)

			if json.Unmarshal(body, &proposal) != nil {
				writer.WriteHeader(http.StatusUnprocessableEntity)

				return
			}

			fake.proposals = append(fake.proposals, proposal)
			writer.WriteHeader(http.StatusCreated)
			_, _ = writer.Write([]byte(`{"code": "x", "review_url": "` + fake.server.URL + `/account/project-imports/x", "terms": 1, "tasks": 0}`))
		case "/api/v1/catalog":
			writer.Header().Set("ETag", `"`+fake.catalogVersion+`"`)

			if request.Header.Get("If-None-Match") == `"`+fake.catalogVersion+`"` {
				writer.WriteHeader(http.StatusNotModified)

				return
			}

			_, _ = writer.Write([]byte(`{"format": 1, "version": "` + fake.catalogVersion + `", "company": "acme", "language": "en", "entries": [
				{"kind": "skill", "level": "domain", "code": "it", "name": "IT"},
				{"kind": "skill", "level": "category", "code": "development", "parent": "it", "name": "Software Development"},
				{"kind": "skill", "level": "group", "code": "php", "parent": "development", "name": "PHP"},
				{"kind": "skill", "level": "skill", "code": "php", "parent": "programming_languages", "name": "PHP", "versions": ["8.3", {"name": "2", "synonyms": ["PHP/FI 2"]}]},
				{"kind": "skill", "level": "skill", "code": "laravel", "parent": "php", "name": "Laravel", "synonyms": ["Laravel Framework"], "own": true},
				{"kind": "skill", "level": "skill", "code": "concurrently", "parent": "development", "name": "concurrently (npm package)",
					"context_synonyms": [{"name": "concurrently", "contexts": ["npm", "Node.js", "package.json"]}]},
				{"kind": "industry", "level": "sector", "code": "trade", "name": "Trade"},
				{"kind": "industry", "level": "industry", "code": "retail", "parent": "trade", "name": "Retail", "translations": {"de": "Einzelhandel"}}]}`))
		case "/api/v1/catalog/suggestions":
			if request.Method == http.MethodGet {
				fake.listQueries = append(fake.listQueries, request.URL.RawQuery)
				_, _ = writer.Write([]byte(`{"counts": {"open": 1, "accepted": 1, "declined": 1}, "terms": [
					{"code": "t2", "kind": "skill", "name": "Quuxware", "count": 3, "state": "open", "status": "open"},
					{"code": "t1", "kind": "skill", "name": "Frobnicator", "count": 1, "state": "accepted", "entry": "skill:skill:frob", "entryName": "Frob"},
					{"code": "t0", "kind": "role", "name": "Chief Wizard", "count": 1, "state": "declined", "reason": "a title, no role"}]}`))

				return
			}

			var asked struct {
				Terms  []api.Suggestion     `json:"terms"`
				Source api.SuggestionSource `json:"source"`
			}
			body, _ := io.ReadAll(request.Body)
			_ = json.Unmarshal(body, &asked)
			fake.suggestions = append(fake.suggestions, asked.Terms...)
			fake.sources = append(fake.sources, asked.Source)
			var answers []api.Suggested

			for _, term := range asked.Terms {
				answer := api.Suggested{Name: term.Name, Kind: "skill", Result: "created", Code: "new"}

				switch strings.ToLower(term.Name) {
				case "php":
					answer.Result, answer.Entry = "known", &api.Found{Kind: "skill", Level: "skill", Code: "php", Name: "PHP"}
				case "quuxware":
					answer.Result, answer.Count = "suggested", 4
				case "test":
					answer.Result, answer.Reason = "excluded", "a general word"
				}

				answers = append(answers, answer)
			}

			_ = json.NewEncoder(writer).Encode(map[string]any{"terms": answers})
		case "/api/v1/catalog/lookup":
			var asked struct {
				Terms []api.Asked `json:"terms"`
			}
			body, _ := io.ReadAll(request.Body)
			_ = json.Unmarshal(body, &asked)
			fake.lookups = append(fake.lookups, asked.Terms...)
			var answers []api.LookedUp

			for _, term := range asked.Terms {
				answer := api.LookedUp{Name: term.Name, Kind: "skill"}

				if term.Kind != "" {
					answer.Kind = term.Kind
				}

				switch strings.ToLower(term.Name) {
				case "laravel", "laravel framework":
					answer.Found = &api.Found{Kind: "skill", Level: "skill", Code: "laravel", Name: "Laravel", Place: []string{"IT", "Software Development", "PHP"}, By: "name"}
				case "php":
					answer.Found = &api.Found{Kind: "skill", Level: "skill", Code: "php", Name: "PHP", By: "name"}
				case "php composer":
					answer.Found = &api.Found{Kind: "skill", Level: "skill", Code: "composer", Name: "Composer (PHP)", By: "name"}
				case "fancy":
					answer.Found = &api.Found{Kind: "skill", Level: "skill", Code: "fancy", Name: "Fancy", By: "name"}
				case "fancypayments":
					answer.Found = &api.Found{Kind: "skill", Level: "group", Code: "payments", Name: "Payments"}
				case "machine learning":
					answer.Found = &api.Found{Kind: "skill", Level: "group", Code: "ml", Name: "Machine Learning", Place: []string{"IT", "Artificial Intelligence"}}
				case "gizmo":
					if slices.Contains(term.Contexts, "npm") {
						answer.Found = &api.Found{Kind: "skill", Level: "skill", Code: "gizmo", Name: "Gizmo (npm package)", By: "context"}
					}
				}

				answers = append(answers, answer)
			}

			_ = json.NewEncoder(writer).Encode(map[string]any{"terms": answers})
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fake.server.Close)

	return fake
}

// isolated gives the test a configuration file of its own and no settings from the environment.
func isolated(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("PROFILEMENT_CONFIG", path)
	t.Setenv("PROFILEMENT_URL", "")
	t.Setenv("PROFILEMENT_TOKEN", "")
	t.Setenv("PROFILEMENT_INSECURE_TLS", "")
	// No notes of the computer's own Claude Code.
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())

	return path
}

// signedInTo stores the server and token as login would.
func signedInTo(t *testing.T, fake *profilement) {
	t.Helper()
	settings, _ := config.Load()
	settings.Server, settings.Token = fake.server.URL, token

	if err := settings.Save(); err != nil {
		t.Fatal(err)
	}
}

// project is a project folder with a composer.json naming Laravel.
func project(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "shop-backend")

	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(folder, "composer.json"), []byte(`{"require": {"php": "^8.3", "laravel/framework": "^13.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	return folder
}

// execute runs the command with the answers as input; its output and error.
func execute(answers string, arguments ...string) (string, error) {
	var out bytes.Buffer
	err := run(arguments, strings.NewReader(answers), &out)

	return out.String(), err
}

func TestLoginChecksTheTokenBeforeKeepingIt(t *testing.T) {
	path := isolated(t)
	fake := newProfilement(t)

	// A refused token is not kept.
	if _, err := execute("1|wrong\n", "login", "--server", fake.server.URL, "--token-stdin"); err == nil || !strings.Contains(err.Error(), "profilement login") {
		t.Fatalf("a wrong token: %v", err)
	}

	if _, err := os.Stat(path); err == nil {
		t.Error("a refused token was kept")
	}

	// Asked for in the terminal: the server, then the token.
	out, err := execute(fake.server.URL+"\n"+token+"\n", "login")

	if err != nil || !strings.Contains(out, "Signed in as Anna Example (Acme)") {
		t.Fatalf("login: %q, %v", out, err)
	}

	settings, _ := config.Load()

	if settings.Token != token || settings.Server != fake.server.URL {
		t.Errorf("kept %+v", settings)
	}

	if out, err = execute("", "whoami"); err != nil || !strings.Contains(out, "Anna Example (Acme) on "+fake.server.URL) {
		t.Errorf("whoami: %q, %v", out, err)
	}

	// Logout forgets it; nothing works without it.
	if _, err = execute("", "logout"); err != nil {
		t.Fatal(err)
	}

	if _, err = execute("", "whoami"); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Errorf("after logout: %v", err)
	}
}

func TestLoginRefusesAServerWithoutHttps(t *testing.T) {
	isolated(t)

	if _, err := execute(token, "login", "--server", "http://www.profilement.com", "--token-stdin"); err == nil || !strings.Contains(err.Error(), "only https") {
		t.Errorf("http server: %v", err)
	}
}

func TestAddSendsNothingUntilConfirmedThenTheFoldersTerms(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	// The name asked (the folder's by default), then "no".
	out, err := execute("\nn\n", "add", folder)

	if err != nil || !strings.Contains(out, "Name of the new project [shop-backend]") || !strings.Contains(out, "Nothing was sent.") || len(fake.proposals) != 0 {
		t.Fatalf("declined: %q, %v, %d sent", out, err, len(fake.proposals))
	}

	// Another name, then the default "yes".
	out, err = execute("Shop backend\n\n", "add", folder)

	if err != nil || len(fake.proposals) != 1 {
		t.Fatalf("add: %q, %v", out, err)
	}

	proposal := fake.proposals[0]

	if proposal.Name != "Shop backend" || proposal.Project != "" || proposal.Source["tool"] != "profilement-cli" || proposal.Source["folder"] != "shop-backend" {
		t.Errorf("proposal %+v", proposal)
	}

	names := map[string]string{}

	for _, term := range proposal.Terms {
		names[term.Name] = term.Version
	}

	if names["Laravel"] != "13.0" || names["PHP"] != "8.3" {
		t.Errorf("terms %+v", proposal.Terms)
	}

	if !strings.Contains(out, "Check and apply it here") || !strings.Contains(out, "/account/project-imports/x") {
		t.Errorf("no review address: %q", out)
	}

	// --name and --yes ask nothing (the flags also after the folder).
	if _, err = execute("", "add", folder, "--name", "Quiet", "--yes"); err != nil || fake.proposals[1].Name != "Quiet" {
		t.Errorf("--yes: %v %+v", err, fake.proposals)
	}
}

func TestUpdateChoosesAProjectAndRemembersItForTheFolder(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	// --yes needs a project the first time.
	if _, err := execute("", "update", folder, "--yes"); err == nil || !strings.Contains(err.Error(), "--project") {
		t.Fatalf("--yes without a project: %v", err)
	}

	// A wrong choice is asked again; the second project is chosen.
	out, err := execute("7\n2\n\n", "update", folder)

	if err != nil || !strings.Contains(out, "Globex · Shop") || !strings.Contains(out, "Choose one number") || len(fake.proposals) != 1 {
		t.Fatalf("update: %q, %v", out, err)
	}

	if fake.proposals[0].Project != "shop" || fake.proposals[0].Name != "Shop" {
		t.Errorf("proposal %+v", fake.proposals[0])
	}

	// Remembered for the folder: offered first next time, enough for --yes.
	settings, _ := config.Load()

	if settings.Projects[folder] != "shop" {
		t.Errorf("remembered %+v", settings.Projects)
	}

	if out, err = execute("\n\n", "update", folder); err != nil || !strings.Contains(out, "Which project [2]") || fake.proposals[1].Project != "shop" {
		t.Errorf("remembered project offered: %q, %v", out, err)
	}

	if _, err = execute("", "update", folder, "--yes"); err != nil || fake.proposals[2].Project != "shop" {
		t.Errorf("--yes with the remembered project: %v", err)
	}

	// A project the account may not change.
	if _, err = execute("", "update", folder, "--project", "nobodys", "--yes"); err == nil || !strings.Contains(err.Error(), "nobodys") {
		t.Errorf("unknown project: %v", err)
	}
}

func TestTheChosenGitTopicsBecomeTasks(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)
	git := func(arguments ...string) {
		command := exec.Command("git", append([]string{"-C", folder}, arguments...)...)
		command.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-10-01T10:00:00", "GIT_COMMITTER_DATE=2026-10-01T10:00:00")

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", arguments, err, output)
		}
	}

	git("init", "-q", "-b", "main")
	git("config", "user.email", "anna@example.com")
	git("config", "user.name", "Anna")
	git("add", "composer.json")
	git("commit", "-q", "-m", "SHOP-12: rework checkout")
	git("commit", "-q", "--allow-empty", "-m", "update admin grids")

	// Two topics: the ticket (suggested, marked *) and a commit's subject; "all" chooses both.
	out, err := execute("Shop\nall\n\n", "add", folder)

	if err != nil || len(fake.proposals) != 1 {
		t.Fatalf("add: %q, %v", out, err)
	}

	if !strings.Contains(out, "*") || !strings.Contains(out, "SHOP-12: Rework checkout") || !strings.Contains(out, "(1 commit, 2026-10-01)") {
		t.Errorf("topics listed: %q", out)
	}

	tasks := fake.proposals[0].Tasks

	if len(tasks) != 2 || tasks[0].StartedOn != "2026-10-01" || tasks[0].Commits != 1 {
		t.Errorf("tasks %+v", tasks)
	}

	if fake.proposals[0].Source["branch"] != "main" {
		t.Errorf("source %+v", fake.proposals[0].Source)
	}

	// The default answer takes only the suggested topics; --no-git none.
	if _, err = execute("Shop\n\n\n", "add", folder); err != nil || len(fake.proposals[1].Tasks) != 1 || fake.proposals[1].Tasks[0].Title != "SHOP-12: Rework checkout" {
		t.Errorf("suggested only: %v %+v", err, fake.proposals[1].Tasks)
	}

	if _, err = execute("", "add", folder, "--no-git", "--yes"); err != nil || len(fake.proposals[2].Tasks) != 0 {
		t.Errorf("--no-git: %v %+v", err, fake.proposals[2].Tasks)
	}
}

func TestExtraTermsAndPresetTopicsSendWithoutQuestions(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)
	git := func(arguments ...string) {
		command := exec.Command("git", append([]string{"-C", folder}, arguments...)...)

		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", arguments, err, output)
		}
	}

	git("init", "-q", "-b", "main")
	git("config", "user.email", "anna@example.com")
	git("config", "user.name", "Anna")
	git("add", "composer.json")
	git("commit", "-q", "-m", "SHOP-12: rework checkout")
	git("commit", "-q", "--allow-empty", "-m", "update admin grids")

	// The topics as JSON, numbered as add offers them.
	out, err := execute("", "topics", folder, "--json")
	var topics []topicEntry

	if err != nil || json.Unmarshal([]byte(out), &topics) != nil || len(topics) != 2 || topics[0].Number != 1 {
		t.Fatalf("topics: %q, %v", out, err)
	}

	suggested := map[bool]string{}

	for _, topic := range topics {
		suggested[topic.Suggested] = topic.Title
	}

	// Terms found beyond the files: one the scan has already (kept as found), one it has not.
	extra := filepath.Join(t.TempDir(), "extra.json")

	if err := os.WriteFile(extra, []byte(`[{"name": "laravel", "version": "9"}, {"name": "Stripe", "file": "config/services.php"}, {"name": " "}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Only the topic that is not suggested, by its number; the answer as JSON.
	number := "1"

	if topics[0].Suggested {
		number = "2"
	}

	out, err = execute("", "add", folder, "--name", "Shop", "--extra", extra, "--topics", number, "--yes", "--json")

	if err != nil || len(fake.proposals) != 1 {
		t.Fatalf("add: %q, %v", out, err)
	}

	proposal := fake.proposals[0]
	byName := map[string]api.Term{}

	for _, term := range proposal.Terms {
		byName[strings.ToLower(term.Name)] = term
	}

	if byName["laravel"].Version != "13.0" || byName["stripe"].File != "config/services.php" || len(proposal.Tasks) != 1 || proposal.Tasks[0].Title != suggested[false] {
		t.Errorf("proposal %+v", proposal)
	}

	if !strings.Contains(out, `"review_url":"`) {
		t.Errorf("no JSON answer: %q", out)
	}

	// "suggested" and a wrong number.
	if _, err = execute("", "add", folder, "--name", "Shop", "--topics", "suggested", "--yes"); err != nil || len(fake.proposals[1].Tasks) != 1 || fake.proposals[1].Tasks[0].Title != suggested[true] {
		t.Errorf("suggested: %v %+v", err, fake.proposals[1].Tasks)
	}

	if _, err = execute("", "add", folder, "--name", "Shop", "--topics", "9", "--yes"); err == nil || !strings.Contains(err.Error(), "--topics") {
		t.Errorf("wrong topic: %v", err)
	}
}

func TestTasksOfAFileAreSentAndCheckedFirst(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)
	file := filepath.Join(t.TempDir(), "tasks.json")
	write := func(content string) {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	write(`[{"title": " Checkout "}, {"title": "Search", "started_on": "2026-01-15", "ended_on": "2026-02-01"}]`)
	out, err := execute("", "add", folder, "--name", "Shop", "--tasks", file, "--yes")

	if err != nil || len(fake.proposals) != 1 {
		t.Fatalf("add: %q, %v", out, err)
	}

	tasks := fake.proposals[0].Tasks

	if len(tasks) != 2 || tasks[0] != (api.Task{Title: "Checkout"}) || tasks[1] != (api.Task{Title: "Search", StartedOn: "2026-01-15", EndedOn: "2026-02-01"}) {
		t.Errorf("tasks %+v", tasks)
	}

	for content, message := range map[string]string{
		`{"title": "Checkout"}`:                          "no JSON list of tasks",
		`[{"title": " "}]`:                               "task 1 has no title",
		`[{"title": "Search", "started_on": "15.1.26"}]`: "YYYY-MM-DD",
	} {
		write(content)

		if _, err := execute("", "add", folder, "--name", "Shop", "--tasks", file, "--yes"); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s: %v", content, err)
		}
	}

	if len(fake.proposals) != 1 {
		t.Errorf("a wrong file was sent: %d proposals", len(fake.proposals))
	}
}

func TestKindsAndTheDescriptionAreSentAndCanBeLeftOut(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	if err := os.WriteFile(filepath.Join(folder, "README.md"), []byte("# Shop backend\n\nAn online shop's backend for a retailer.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	extra := filepath.Join(t.TempDir(), "extra.json")

	if err := os.WriteFile(extra, []byte(`[{"name": "Online Shop", "kind": "classification"}, {"name": "Laravel", "kind": "skill"}, {"name": "Retail", "kind": "industry"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execute("", "add", folder, "--name", "Shop", "--extra", extra, "--no-git", "--yes")

	if err != nil || len(fake.proposals) != 1 {
		t.Fatalf("add: %q, %v", out, err)
	}

	kinds := map[string]string{}

	for _, term := range fake.proposals[0].Terms {
		kinds[term.Name] = term.Kind
	}

	// "skill" is the default kind and sent as none; a skill the scan found is not sent twice.
	if kinds["Online Shop"] != "classification" || kinds["Retail"] != "industry" || kinds["Laravel"] != "" || len(fake.proposals[0].Terms) != 5 {
		t.Errorf("terms %+v", fake.proposals[0].Terms)
	}

	if fake.proposals[0].Description != "# Shop backend\n\nAn online shop's backend for a retailer." || !strings.Contains(out, "Description: 56 characters from README.md.") {
		t.Errorf("description %q, output %q", fake.proposals[0].Description, out)
	}

	// Left out, or a text of one's own.
	own := filepath.Join(t.TempDir(), "about.txt")

	if err := os.WriteFile(own, []byte(" A shop backend. \n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err = execute("", "add", folder, "--name", "Shop", "--no-description", "--no-git", "--yes"); err != nil || fake.proposals[1].Description != "" {
		t.Errorf("--no-description: %v %q", err, fake.proposals[1].Description)
	}

	if _, err = execute("", "add", folder, "--name", "Shop", "--description", own, "--no-git", "--yes"); err != nil || fake.proposals[2].Description != "A shop backend." {
		t.Errorf("--description: %v %q", err, fake.proposals[2].Description)
	}

	// An unknown kind is refused before anything is sent.
	if err := os.WriteFile(extra, []byte(`[{"name": "Retail", "kind": "sector"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err = execute("", "add", folder, "--name", "Shop", "--extra", extra, "--yes"); err == nil || !strings.Contains(err.Error(), `kind "sector"`) || len(fake.proposals) != 3 {
		t.Errorf("unknown kind: %v", err)
	}
}

func TestClaudeCodesNotesAreOnlyAddedWhenAskedFor(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)
	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(folder, "-")
	memory := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", slug, "memory")

	if err := os.MkdirAll(memory, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(memory, "overview.md"), []byte("---\nname: overview\n---\nA note on the project.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := execute("", "scan", folder, "--description"); err != nil || strings.Contains(out, "A note on the project.") {
		t.Errorf("scan without --claude-notes: %q, %v", out, err)
	}

	if out, err := execute("", "scan", folder, "--description", "--claude-notes"); err != nil || !strings.Contains(out, "A note on the project.") {
		t.Errorf("scan --claude-notes: %q, %v", out, err)
	}

	if _, err := execute("", "add", folder, "--name", "Shop", "--no-git", "--yes"); err != nil || strings.Contains(fake.proposals[0].Description, "A note") {
		t.Errorf("add without --claude-notes: %v %q", err, fake.proposals[0].Description)
	}

	if _, err := execute("", "add", folder, "--name", "Shop", "--claude-notes", "--no-git", "--yes"); err != nil || !strings.Contains(fake.proposals[1].Description, "A note on the project.") {
		t.Errorf("add --claude-notes: %v %q", err, fake.proposals[1].Description)
	}
}

func TestPatternsOfTheCodeAreSentWithTheirEvidenceAndCanBeLeftOut(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)
	code := filepath.Join(folder, "app", "Loans")

	if err := os.MkdirAll(code, 0o755); err != nil {
		t.Fatal(err)
	}

	for name, source := range map[string]string{
		"LoanRepository.php":   `<?php namespace App\Loans; class LoanRepository {}`,
		"MemberRepository.php": `<?php namespace App\Loans; class MemberRepository {}`,
	} {
		if err := os.WriteFile(filepath.Join(code, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, err := execute("", "scan", folder)

	if err != nil || !strings.Contains(out, "and 1 pattern its code shows (offered unticked):\n  Repository pattern (2 classes, e.g. app/Loans/LoanRepository.php, app/Loans/MemberRepository.php)") {
		t.Errorf("scan: %q, %v", out, err)
	}

	if out, _ = execute("", "scan", folder, "--no-patterns"); strings.Contains(out, "Repository pattern") {
		t.Errorf("scan --no-patterns: %q", out)
	}

	if _, err = execute("", "add", folder, "--name", "Loans", "--no-git", "--yes"); err != nil {
		t.Fatal(err)
	}

	evidence := map[string]string{}

	for _, term := range fake.proposals[0].Terms {
		evidence[term.Name] = term.Evidence
	}

	if evidence["Repository pattern"] != "2 classes, e.g. app/Loans/LoanRepository.php, app/Loans/MemberRepository.php" || evidence["Laravel"] != "" {
		t.Errorf("terms %+v", fake.proposals[0].Terms)
	}

	if _, err = execute("", "add", folder, "--name", "Loans", "--no-patterns", "--no-git", "--yes"); err != nil {
		t.Fatal(err)
	}

	for _, term := range fake.proposals[1].Terms {
		if term.Evidence != "" {
			t.Errorf("--no-patterns sent %+v", term)
		}
	}
}

func TestProjectsAreListedForAChoice(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)

	out, err := execute("", "projects", "--json")
	var projects []api.Project

	if err != nil || json.Unmarshal([]byte(out), &projects) != nil || len(projects) != 2 || projects[1].Code != "shop" {
		t.Fatalf("projects: %q, %v", out, err)
	}

	if out, _ = execute("", "projects"); !strings.Contains(out, "shop  Globex · Shop") {
		t.Errorf("projects: %q", out)
	}
}

func TestScanSendsNothingAndPrintsJson(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	out, err := execute("", "scan", folder, "--json")

	if err != nil {
		t.Fatal(err)
	}

	var terms []api.Term

	if json.Unmarshal([]byte(out), &terms) != nil || len(terms) < 3 {
		t.Fatalf("json: %q", out)
	}

	if out, err = execute("", "scan", folder); err != nil || !strings.Contains(out, "Laravel 13.0") {
		t.Errorf("scan: %q, %v", out, err)
	}

	if len(fake.requests) != 0 {
		t.Errorf("scan talked to the server: %v", fake.requests)
	}
}

// The catalog is kept beside the configuration and fetched again only when the server says it changed.
func TestTheCatalogIsKeptAndSearched(t *testing.T) {
	path := isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)

	out, err := execute("", "catalog")

	if err != nil || !strings.Contains(out, "The catalog of acme: 8 entries, 1 of them the company's own.") ||
		!strings.Contains(out, "3 skills with 0 specifications") || !strings.Contains(out, "1 industries") {
		t.Fatalf("catalog: %q, %v", out, err)
	}

	kept := filepath.Join(filepath.Dir(path), "catalog-"+strings.ReplaceAll(strings.TrimPrefix(fake.server.URL, "http://"), ":", "_")+".json")

	if info, err := os.Stat(kept); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the local copy: %v %v", info, err)
	}

	// Unchanged: the server answers 304 and the local copy is used.
	fake.requests = nil

	if out, err = execute("", "catalog", "--search", "einzel"); err != nil || !strings.Contains(out, "Retail  industry · Trade") {
		t.Errorf("search by a translation: %q, %v", out, err)
	}

	if out, err = execute("", "catalog", "--search", "laravel framework"); err != nil ||
		!strings.Contains(out, "Laravel  skill · IT › Software Development › PHP  (own)  [Laravel Framework]") {
		t.Errorf("search by a synonym, with the place: %q, %v", out, err)
	}

	var found []searchResult

	if out, err = execute("", "catalog", "--search", "php", "--json"); err != nil || json.Unmarshal([]byte(out), &found) != nil || len(found) != 2 {
		t.Errorf("search as JSON: %q, %v", out, err)
	}

	// A skill's parent is on the level above it (the group "php"), never the skill of the same code.
	if len(found) == 2 && strings.Join(found[1].Place, " › ") != "" {
		t.Errorf("the skill PHP names a parent that is not there: %v", found[1].Place)
	}

	var catalog api.Catalog

	if out, err = execute("", "catalog", "--json"); err != nil || json.Unmarshal([]byte(out), &catalog) != nil || len(catalog.Entries[3].Versions) != 2 ||
		catalog.Entries[3].Versions[1].Synonyms[0] != "PHP/FI 2" {
		t.Errorf("catalog as JSON: %v", err)
	}

	if strings.Join(fake.requests, ",") != "GET /api/v1/catalog,GET /api/v1/catalog,GET /api/v1/catalog,GET /api/v1/catalog" {
		t.Errorf("requests: %v", fake.requests)
	}

	// Changed: the new catalog replaces the copy.
	fake.catalogVersion = "v2"

	if _, err = execute("", "catalog"); err != nil {
		t.Fatal(err)
	}

	content, _ := os.ReadFile(kept)

	if !strings.Contains(string(content), `"etag":"\"v2\""`) {
		t.Errorf("the copy was not replaced: %.200s", content)
	}
}

func TestLookupSaysWhatTheCatalogKnows(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	extra := filepath.Join(t.TempDir(), "extra.json")

	if err := os.WriteFile(extra, []byte(`[{"name": "Laravel Framework", "version": "11.9"}, {"name": "Shipbuilding", "kind": "industry"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execute("", "lookup", "Quuxware", "PHP", "--extra", extra)

	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Known to the catalog (2):", "  PHP\n", "  Laravel Framework 11.9 → Laravel  (IT › Software Development › PHP)",
		"Not in the catalog (2):\n  Quuxware, Shipbuilding"} {
		if !strings.Contains(out, want) {
			t.Errorf("lookup lacks %q:\n%s", want, out)
		}
	}

	if len(fake.lookups) != 4 || fake.lookups[3].Kind != "industry" || fake.lookups[2].Version != "11.9" {
		t.Errorf("looked up: %+v", fake.lookups)
	}

	out, _ = execute("", "lookup", "Machine Learning")

	if !strings.Contains(out, "  Machine Learning  (IT › Artificial Intelligence)  only as a group, no skill of its own") {
		t.Errorf("a field the catalog knows only as a group:\n%s", out)
	}

	if _, err := execute("", "lookup", "Retail", "--kind", "sector"); err == nil || !strings.Contains(err.Error(), "--kind") {
		t.Errorf("an unknown kind: %v", err)
	}

	if _, err := execute("", "lookup"); err == nil {
		t.Error("nothing to look up was accepted")
	}
}

func TestExcludedNamesAndPackagesAreLeftOutOfScansAndSendingAndSaidSo(t *testing.T) {
	path := isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	if err := os.WriteFile(filepath.Join(folder, "composer.json"), []byte(`{"require": {"php": "^8.3", "laravel/framework": "^13.0", "acme/base": "^1.5", "acme/tools": "^2.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := execute("", "exclude"); err != nil || !strings.Contains(out, "Nothing is excluded") {
		t.Errorf("empty list: %q, %v", out, err)
	}

	if out, err := execute("", "exclude", "acme/*", "ACME/*", "PHP"); err != nil || !strings.Contains(out, "acme/*\n  PHP") || strings.Count(out, "acme") != 1 {
		t.Errorf("exclude: %q, %v", out, err)
	}

	content, _ := os.ReadFile(path)

	if !strings.Contains(string(content), `"exclude"`) {
		t.Errorf("the list was not kept: %s", content)
	}

	out, err := execute("", "scan", folder)

	if err != nil {
		t.Fatal(err)
	}

	offered, left, _ := strings.Cut(out, "Left out by your exclude setting:")
	left, _, _ = strings.Cut(left, "\n")

	if strings.Contains(strings.ToLower(offered), "acme") || strings.Contains(strings.ToLower(offered), "tools") || strings.Contains(strings.ReplaceAll(offered, "PHP Composer", ""), "PHP") || !strings.Contains(offered, "Laravel 13.0") {
		t.Errorf("scan: %q", out)
	}

	if len(strings.Split(left, ",")) != 3 || !strings.Contains(left, "PHP") {
		t.Errorf("the scan did not say what it left out: %q", out)
	}

	if _, err := execute("", "add", folder, "--name", "Shop", "--no-git", "--no-description", "--yes"); err != nil || len(fake.proposals) != 1 {
		t.Fatal(err)
	}

	for _, term := range fake.proposals[0].Terms {
		if term.Name == "PHP" || strings.HasPrefix(term.Package, "acme/") {
			t.Errorf("an excluded term was sent: %+v", term)
		}
	}

	if out, err := execute("", "exclude", "--remove", "php"); err != nil || strings.Contains(out, "PHP") {
		t.Errorf("remove: %q, %v", out, err)
	}

	if _, err := execute("", "exclude", "--remove", "nothing-like-it"); err == nil {
		t.Error("removing an entry not on the list was accepted")
	}

	if _, err := execute("", "exclude", "*"); err == nil {
		t.Error("an entry leaving out everything was accepted")
	}
}

func TestScanWithTheCatalog(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := project(t)

	out, err := execute("", "scan", folder, "--catalog")

	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "The catalog knows 3 of these 3.") || !strings.Contains(out, "Under another name or as a part of a skill:\n  PHP Composer → Composer (PHP)") {
		t.Errorf("scan --catalog: %q", out)
	}

	var checked []checkedTerm

	if out, err = execute("", "scan", folder, "--catalog", "--json"); err != nil || json.Unmarshal([]byte(out), &checked) != nil {
		t.Fatalf("json: %q, %v", out, err)
	}

	for _, term := range checked {
		if term.Name == "Laravel" && (term.Found == nil || term.Found.Code != "laravel" || term.Package != "laravel/framework") {
			t.Errorf("Laravel: %+v %+v", term.Term, term.Found)
		}
	}

	if len(checked) != 3 || strings.Count(out, `"found":`) != 3 {
		t.Errorf("every term carries found: %s", out)
	}
}

func TestAPluginsProductIsAddedWhenTheCatalogKnowsIt(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := t.TempDir()

	for name, content := range map[string]string{
		"composer.json": `{"require": {"store.example.com/fancypayments": "^5.0"}}`,
		"composer.lock": `{"packages": [{"name": "store.example.com/fancypayments", "version": "5.10.0", "dist": {"type": "zip"},
			"extra": {"label": {"en-GB": "Fancy Payments"}}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, err := execute("", "scan", folder, "--catalog", "--no-patterns")

	if err != nil {
		t.Fatal(err)
	}

	// The plugin stays; its product comes beside it, without the plugin's version; a field (group) is no product.
	if !strings.Contains(out, "Fancy Payments 5.10.0, Fancy\n") || strings.Contains(out, "Payments (group)") {
		t.Errorf("scan --catalog: %s", out)
	}

	if out, _ = execute("", "scan", folder, "--no-patterns"); strings.Contains(out, "Fancy,") {
		t.Errorf("without the catalog nothing is guessed: %s", out)
	}
}

func TestSuggestOffersTermsForTheCompanysListAndSaysWhatBecameOfThem(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	extra := filepath.Join(t.TempDir(), "suggest.json")

	if err := os.WriteFile(extra, []byte(`[{"name": "Grand Wizard", "kind": "role", "contexts": ["magic"]}, {"name": "Test"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execute("", "suggest", "pg_trgm", "Quuxware", "PHP", "--context", "PostgreSQL, search", "--extra", extra, "--label", "a trial")

	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Added to the company's list of terms (2):\n  pg_trgm\n  Grand Wizard",
		"Listed already, met once more (1):\n  Quuxware (met 4 times)", "Known to the catalog, not listed (1):\n  PHP",
		"Left out (1):\n  Test: a general word"} {
		if !strings.Contains(out, want) {
			t.Errorf("suggest lacks %q:\n%s", want, out)
		}
	}

	if len(fake.suggestions) != 5 || strings.Join(fake.suggestions[0].Contexts, "|") != "PostgreSQL|search" ||
		fake.suggestions[3].Kind != "role" || fake.sources[0].Label != "profilement-cli dev: a trial" {
		t.Errorf("sent: %+v from %+v", fake.suggestions, fake.sources)
	}

	if _, err := execute("", "suggest"); err == nil {
		t.Error("nothing to suggest was accepted")
	}

	if _, err := execute("", "suggest", "X", "--kind", "sector"); err == nil {
		t.Error("an unknown kind was accepted")
	}

	out, err = execute("", "suggestions")

	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"terms from cli: 1 open, 1 accepted, 1 declined", "(3, the latest first)",
		"open     Quuxware (skill, met 3 times)", "accepted Frobnicator (skill, met once) → Frob",
		"declined Chief Wizard (role, met once): a title, no role"} {
		if !strings.Contains(out, want) {
			t.Errorf("suggestions lacks %q:\n%s", want, out)
		}
	}

	// The CLI's own terms by default, since the list holds every term of the company's job ads too.
	if _, err := execute("", "suggestions", "--source", "all", "--state", "open", "--limit", "50"); err != nil {
		t.Fatal(err)
	}

	if len(fake.listQueries) != 2 || fake.listQueries[0] != "source=cli" || fake.listQueries[1] != "limit=50&state=open" {
		t.Errorf("the list was read with %q", fake.listQueries)
	}

	for _, wrong := range [][]string{{"--state", "pending"}, {"--source", "web"}, {"--limit", "-1"}} {
		if _, err := execute("", append([]string{"suggestions"}, wrong...)...); err == nil {
			t.Errorf("suggestions %v was accepted", wrong)
		}
	}
}

func TestSuggestFromAScanSendsWhatTheCatalogDoesNotKnow(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := t.TempDir()

	if err := os.WriteFile(filepath.Join(folder, "composer.json"), []byte("{\"require-dev\": {\n  \"php\": \"^8.3\",\n  \"acme/quuxware\": \"^1.0\"\n}}"), 0o644); err != nil {
		t.Fatal(err)
	}

	lock := `{"packages-dev": [{"name": "acme/quuxware", "version": "1.2.3", "description": "Quuxes.", "homepage": "https://quux.example.com"}]}`

	if err := os.WriteFile(filepath.Join(folder, "composer.lock"), []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := execute("", "suggest", "--scan", folder); err != nil {
		t.Fatal(err)
	}

	// PHP and PHP Composer are known to the catalog (the fake's lookup); only quuxware is suggested.
	if len(fake.suggestions) != 1 || fake.suggestions[0].Name != "quuxware" ||
		strings.Join(fake.suggestions[0].Contexts, "|") != "composer|PHP|composer.json|acme/quuxware" || fake.sources[0].Label != "profilement-cli dev: "+filepath.Base(folder) {
		t.Errorf("sent: %+v from %+v", fake.suggestions, fake.sources)
	}

	want := api.Suggestion{Name: "quuxware", Contexts: fake.suggestions[0].Contexts, Quote: `"acme/quuxware": "^1.0"`,
		File: "composer.json", URL: "https://quux.example.com", Description: "Quuxes.", Package: "acme/quuxware",
		Version: "1.2.3", Dev: true, Ecosystem: "composer", FoundBy: "dependency"}

	if got := fake.suggestions[0]; !reflect.DeepEqual(got, want) {
		t.Errorf("sent %+v, want %+v", got, want)
	}
}

func TestANameTheCatalogTakesOnlyInAContextIsKnownWhenTheScanFoundItThere(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	npm, pip := t.TempDir(), t.TempDir()

	if err := os.WriteFile(filepath.Join(npm, "package.json"), []byte(`{"devDependencies": {"concurrently": "^9.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// A Python package of that name is not the npm package.
	if err := os.WriteFile(filepath.Join(pip, "requirements.txt"), []byte("concurrently==0.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execute("", "scan", npm, "--catalog")

	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "concurrently → concurrently (npm package)") {
		t.Errorf("scan --catalog: %q", out)
	}

	for _, folder := range []string{npm, pip} {
		if _, err := execute("", "suggest", "--scan", folder); err != nil {
			t.Fatal(err)
		}
	}

	var suggested []string

	for _, suggestion := range fake.suggestions {
		if suggestion.Name == "concurrently" {
			suggested = append(suggested, suggestion.Ecosystem)
		}
	}

	if strings.Join(suggested, ",") != "pip" {
		t.Errorf("suggested as concurrently: %v (only the Python package is unknown)", suggested)
	}
}

func TestTheLookupSendsTheWordsATermWasMetBesideAndTakesTheServersAnswerByThem(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	folder := t.TempDir()

	if err := os.WriteFile(filepath.Join(folder, "package.json"), []byte(`{"dependencies": {"gizmo": "^2.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := execute("", "scan", folder, "--catalog")

	if err != nil {
		t.Fatal(err)
	}

	// The fake's lookup knows gizmo only beside npm; the local catalog copy doesn't know it at all.
	if !strings.Contains(out, "gizmo → Gizmo (npm package)") {
		t.Errorf("scan --catalog: %q", out)
	}

	var sent []string

	for _, asked := range fake.lookups {
		if asked.Name == "gizmo" {
			sent = asked.Contexts
		}
	}

	if strings.Join(sent, "|") != "npm|Node.js|JavaScript|package.json|gizmo" {
		t.Errorf("gizmo's contexts sent: %q", sent)
	}

	out, err = execute("", "lookup", "gizmo", "--context", "npm, package.json")

	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "gizmo → Gizmo (npm package)  by its context") {
		t.Errorf("lookup --context: %q", out)
	}

	if out, _ = execute("", "lookup", "gizmo"); !strings.Contains(out, "Not in the catalog (1):\n  gizmo") {
		t.Errorf("lookup without contexts: %q", out)
	}
}

func TestATermsDetailsAreCutToTheAPIsLimitsOrLeftOut(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	extra := filepath.Join(t.TempDir(), "suggest.json")
	encoded, _ := json.Marshal([]api.Suggestion{{Name: "Quux", Quote: strings.Repeat("q", 600), File: strings.Repeat("f", 300),
		URL: "https://example.com/" + strings.Repeat("u", 500), Description: strings.Repeat("d", 1200),
		Package: strings.Repeat("p", 300), Version: strings.Repeat("1", 70), Ecosystem: "composer", FoundBy: strings.Repeat("b", 40)}})

	if err := os.WriteFile(extra, encoded, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := execute("", "suggest", "--extra", extra); err != nil {
		t.Fatal(err)
	}

	sent := fake.suggestions[0]

	if len([]rune(sent.Quote)) != 500 || len([]rune(sent.File)) != 255 || len([]rune(sent.Description)) != 1000 ||
		len([]rune(sent.Package)) != 255 || sent.URL != "" || sent.Version != "" || sent.FoundBy != "" || sent.Ecosystem != "composer" {
		t.Errorf("sent: %+v", sent)
	}
}

func TestContextsAreKeptWithinTheAPIsLimits(t *testing.T) {
	isolated(t)
	fake := newProfilement(t)
	signedInTo(t, fake)
	var contexts []string

	for index := range 25 {
		contexts = append(contexts, "word"+strconv.Itoa(index))
	}

	contexts = append([]string{strings.Repeat("x", 200), "", "word0"}, contexts...)
	extra := filepath.Join(t.TempDir(), "suggest.json")
	encoded, _ := json.Marshal([]api.Suggestion{{Name: "Quux", Contexts: contexts}})

	if err := os.WriteFile(extra, encoded, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := execute("", "suggest", "--extra", extra); err != nil {
		t.Fatal(err)
	}

	sent := fake.suggestions[0].Contexts

	if len(sent) != 20 || len([]rune(sent[0])) != 120 || sent[1] != "word0" || sent[2] != "word1" {
		t.Errorf("contexts sent: %q", sent)
	}
}

func TestAFieldKnownOnlyAsAGroupIsNotCountedAsKnown(t *testing.T) {
	var out strings.Builder

	printChecked(&out, []checkedTerm{
		{Term: scan.Term{Name: "PHP"}, Found: &api.Found{Level: "skill", Name: "PHP"}},
		{Term: scan.Term{Name: "Machine Learning"}, Found: &api.Found{Level: "group", Name: "Machine Learning"}},
		{Term: scan.Term{Name: "Quuxware"}},
	})

	for _, want := range []string{"The catalog knows 1 of these 3.", "Only as a field, no entry of their own:\n  Machine Learning → Machine Learning (group)",
		"Not in the catalog:\n  Quuxware"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, out.String())
		}
	}
}

func TestHelpVersionAndMistakes(t *testing.T) {
	isolated(t)

	if out, err := execute("", "help"); err != nil || !strings.Contains(out, "profilement login") {
		t.Errorf("help: %q, %v", out, err)
	}

	if out, _ := execute("", "version"); !strings.Contains(out, "profilement dev") {
		t.Errorf("version: %q", out)
	}

	if _, err := execute("", "upload"); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Errorf("unknown command: %v", err)
	}

	if _, err := execute("", "add", "/no/such/folder"); err == nil || !strings.Contains(err.Error(), "is no folder") {
		t.Errorf("no folder: %v", err)
	}

	if _, err := execute("", "add", t.TempDir()); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Errorf("not signed in: %v", err)
	}
}
