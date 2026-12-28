// Command profilement sends what a project uses — its tools, frameworks, libraries and the topics of its Git history
// — from the project's folder to Profilement, where its owner checks it before it is added to a project.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/profilement-app/cli/internal/api"
	"github.com/profilement-app/cli/internal/config"
	"github.com/profilement-app/cli/internal/describe"
	"github.com/profilement-app/cli/internal/gitlog"
	"github.com/profilement-app/cli/internal/patterns"
	"github.com/profilement-app/cli/internal/prompt"
	"github.com/profilement-app/cli/internal/scan"
)

// version is set when a release is built (-ldflags "-X main.version=…").
var version = "dev"

// maxTopics is how many of the newest Git topics are offered.
const maxTopics = 100

const usage = `profilement — send what a project uses to Profilement

Usage:
  profilement login [--server URL] [--token-stdin]   connect this computer with your account (a token of the settings page)
  profilement logout                                 forget the token
  profilement whoami                                 show the account the token belongs to
  profilement scan [FOLDER] [--json] [--description] show what would be sent (nothing is sent; --description: the text,
                   [--no-patterns] [--catalog]       --no-patterns: without the patterns read from the PHP code,
                                                     --catalog: say which terms Profilement's catalog knows)
  profilement topics [FOLDER] [--json]               list your Git topics, numbered as add and update offer them
  profilement projects [--json]                      list the projects update may name
  profilement catalog [--search TEXT] [--json]       the catalog your company sees (kept here, fetched when it changed)
  profilement lookup [NAME…] [--kind KIND]           which catalog entry each name matches (as the review page
                     [--context WORDS] [--extra FILE] matches them); --context: words they were met beside,
                     [--json]                        comma-separated; --extra: [{"name", "kind", "contexts"}]
  profilement suggest [NAME…] [--kind KIND]          offer terms the catalog lacks for your company's list of terms
                      [--context WORDS] [--extra FILE] (--context: words they were met beside, comma-separated;
                      [--scan FOLDER] [--project CODE] --extra: [{"name", "kind", "contexts"}]; --scan: what the
                      [--label TEXT] [--json]        folder's scan finds and the catalog does not know, each with the
                                                     line naming it, file, package, version, ecosystem, how it was
                                                     found, description and homepage)
  profilement suggestions [--state STATE] [--json]   your company's list of terms and what became of them, the latest
                          [--source SOURCE] [--limit N] first, with the counts per state (--state: open, accepted,
                                                     declined; --source: cli (default), job, suggestion, catalog or
                                                     all; --limit: Profilement's default 5000, at most 20000)
  profilement exclude [NAME…] [--remove] [--json]    names and packages scans leave out (your own labels; "acme/*":
                                                     every package of acme); kept on this computer, never sent
  profilement add [FOLDER] [--name NAME]             propose a new project
  profilement update [FOLDER] [--project CODE]       propose an update of one of your projects
  profilement version

Options of add and update:
  --no-git           send no Git topics
  --author EMAIL     whose commits become topics (default: git config user.email)
  --topics LIST      the topics to send without asking: numbers like 1,3-5, "all", "none", "suggested"
  --tasks FILE       more tasks to send, a JSON list like [{"title": "Checkout", "started_on": "2026-01-15", "ended_on": ""}]
                     (the dates may be left out), beside the Git topics chosen
  --extra FILE       more terms to send, a JSON list like [{"name": "Stripe", "version": "", "file": "config/services.php"}];
                     "kind": "classification", "role" or "industry" for what is no skill
  --description FILE send this text as the project's description instead of the collected one
  --no-description   send no description (by default the manifests' description and the README, without code
                     blocks and secret-looking lines)
  --claude-md        add the project's CLAUDE.md to the description (often internal notes: check it with
                     "scan --description --claude-md" first)
  --claude-notes     add the notes Claude Code keeps on the folder to the description (working notes: check them
                     with "scan --description --claude-notes" first)
  --no-patterns      send no design and architecture patterns read from the PHP code (Repository, Decorator, CQRS …;
                     each with how many classes show it and some of their files, offered unticked)
  --yes              ask nothing: the suggested topics, no questions (update needs --project once)
  --json             print the answer (review address) as JSON

Nothing is added to a project before you check it on the review page whose address is printed.
The settings are kept in %s (or $PROFILEMENT_CONFIG); $PROFILEMENT_URL and $PROFILEMENT_TOKEN override them.
`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(arguments []string, in io.Reader, out io.Writer) error {
	if len(arguments) == 0 || arguments[0] == "help" || arguments[0] == "--help" || arguments[0] == "-h" {
		path, _ := config.Path()
		fmt.Fprintf(out, usage, path)

		return nil
	}

	ask := prompt.New(in, out)
	command, rest := arguments[0], arguments[1:]

	switch command {
	case "version", "--version":
		fmt.Fprintln(out, "profilement", version)

		return nil
	case "login":
		return login(rest, in, ask, out)
	case "logout":
		return logout(out)
	case "whoami":
		return whoami(out)
	case "scan":
		return scanCommand(rest, out)
	case "topics":
		return topicsCommand(rest, out)
	case "projects":
		return projectsCommand(rest, out)
	case "catalog":
		return catalogCommand(rest, out)
	case "lookup":
		return lookupCommand(rest, out)
	case "suggest":
		return suggestCommand(rest, out)
	case "suggestions":
		return suggestionsCommand(rest, out)
	case "exclude":
		return excludeCommand(rest, out)
	case "add", "update":
		return send(command, rest, ask, out)
	}

	return fmt.Errorf("unknown command %q (see \"profilement help\")", command)
}

func client(settings *config.Config) *api.Client {
	return api.New(settings.Server, settings.Token, "profilement-cli/"+version)
}

func login(arguments []string, in io.Reader, ask *prompt.Prompter, out io.Writer) error {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	server := flags.String("server", "", "the Profilement server")
	fromStdin := flags.Bool("token-stdin", false, "read the token from the standard input")

	if err := flags.Parse(arguments); err != nil {
		return err
	}

	settings, err := config.Load()

	if err != nil {
		return err
	}

	address := *server

	if address == "" && !*fromStdin {
		if address, err = ask.Ask("Profilement server", settings.Server); err != nil {
			return err
		}
	}

	if address == "" {
		address = settings.Server
	}

	if settings.Server, err = config.CheckServer(address); err != nil {
		return err
	}

	var token string

	if *fromStdin {
		content, err := io.ReadAll(io.LimitReader(in, 4096))

		if err != nil {
			return err
		}

		token = strings.TrimSpace(string(content))
	} else {
		fmt.Fprintln(out, "Create a token on your settings page in Profilement (card \"Access tokens\") and paste it here.")

		if token, err = ask.Ask("Token", ""); err != nil {
			return err
		}
	}

	if token == "" {
		return errors.New("no token given")
	}

	settings.Token = token
	me, err := client(settings).Me()

	if err != nil {
		return err
	}

	if err := settings.Save(); err != nil {
		return err
	}

	path, _ := config.Path()
	fmt.Fprintf(out, "Signed in as %s (%s). Kept in %s.\n", me.Name, me.Company.Name, path)

	return nil
}

func logout(out io.Writer) error {
	settings, err := config.Load()

	if err != nil {
		return err
	}

	settings.Token = ""

	if err := settings.Save(); err != nil {
		return err
	}

	fmt.Fprintln(out, "The token is forgotten on this computer. Delete it on your settings page too, if you no longer use it.")

	return nil
}

func whoami(out io.Writer) error {
	settings, err := signedIn()

	if err != nil {
		return err
	}

	me, err := client(settings).Me()

	if err != nil {
		return err
	}

	fmt.Fprintf(out, "%s (%s) on %s\n", me.Name, me.Company.Name, settings.Server)

	return nil
}

func signedIn() (*config.Config, error) {
	settings, err := config.Load()

	if err != nil {
		return nil, err
	}

	if settings.Token == "" {
		return nil, errors.New("not signed in: run \"profilement login\" first")
	}

	if settings.Server, err = config.CheckServer(settings.Server); err != nil {
		return nil, err
	}

	return settings, nil
}

// folderOf is the absolute folder of the arguments (the current one without).
func folderOf(flags *flag.FlagSet) (string, error) {
	folder := "."

	if flags.NArg() > 0 {
		folder = flags.Arg(0)
	}

	absolute, err := filepath.Abs(folder)

	if err != nil {
		return "", err
	}

	if info, err := os.Stat(absolute); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is no folder", absolute)
	}

	return absolute, nil
}

// parseInterspersed parses flags before and after the folder ("add . --name X" and "add --name X .").
func parseInterspersed(flags *flag.FlagSet, arguments []string) error {
	var positional []string

	for len(arguments) > 0 {
		if err := flags.Parse(arguments); err != nil {
			return err
		}

		arguments = flags.Args()

		if len(arguments) > 0 {
			positional = append(positional, arguments[0])
			arguments = arguments[1:]
		}
	}

	return flags.Parse(positional)
}

func scanCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the terms as JSON")
	showDescription := flags.Bool("description", false, "print the description add and update would send")
	claudeMD := flags.Bool("claude-md", false, "with the project's CLAUDE.md")
	claudeNotes := flags.Bool("claude-notes", false, "with the notes Claude Code keeps on the folder")
	noPatterns := flags.Bool("no-patterns", false, "without the patterns read from the PHP code")
	withCatalog := flags.Bool("catalog", false, "say which terms Profilement's catalog knows (asks the server)")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	folder, err := folderOf(flags)

	if err != nil {
		return err
	}

	if *showDescription {
		description := describe.Folder(folder, notesDir(*claudeNotes), *claudeMD)

		if *asJSON {
			encoder := json.NewEncoder(out)
			encoder.SetIndent("", "  ")

			return encoder.Encode(description)
		}

		printDescription(out, description)

		if description.Text != "" {
			fmt.Fprintf(out, "\n%s\n", description.Text)
		}

		return nil
	}

	terms, left, err := projectTerms(folder, !*noPatterns)

	if err != nil {
		return err
	}

	var checked []checkedTerm

	if *withCatalog {
		settings, err := signedIn()

		if err != nil {
			return fmt.Errorf("--catalog: %w", err)
		}

		terms = withGuessedProducts(client(settings), terms)

		if checked, err = checkTerms(terms); err != nil {
			return err
		}
	}

	if *asJSON {
		if *withCatalog {
			return printJSON(out, checked)
		}

		return printJSON(out, terms)
	}

	printTerms(out, terms)
	printExcluded(out, left)

	if *withCatalog {
		printChecked(out, checked)
	}

	printDescription(out, describe.Folder(folder, notesDir(*claudeNotes), *claudeMD))

	if gitlog.IsRepository(folder) {
		if commits, err := gitlog.Commits(folder, gitlog.UserEmail(folder)); err == nil {
			fmt.Fprintf(out, "\nGit: %d of your commits in %d topics (add and update offer them as tasks).\n", len(commits), len(gitlog.Topics(commits)))
		}
	}

	return nil
}

// topicEntry is a topic as `topics --json` lists it.
type topicEntry struct {
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	Suggested bool   `json:"suggested"`
	Commits   int    `json:"commits"`
	Start     string `json:"start"`
	End       string `json:"end"`
}

// offeredTopics are the author's newest topics, as add and update number them.
func offeredTopics(folder, author string) ([]gitlog.Topic, string, error) {
	if !gitlog.IsRepository(folder) {
		return nil, author, nil
	}

	if author == "" {
		author = gitlog.UserEmail(folder)
	}

	commits, err := gitlog.Commits(folder, author)

	if err != nil {
		return nil, author, err
	}

	topics := gitlog.Topics(commits)

	if len(topics) > maxTopics {
		topics = topics[:maxTopics]
	}

	return topics, author, nil
}

func topicsCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("topics", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the topics as JSON")
	authorFlag := flags.String("author", "", "whose commits become topics")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	folder, err := folderOf(flags)

	if err != nil {
		return err
	}

	topics, author, err := offeredTopics(folder, *authorFlag)

	if err != nil {
		return err
	}

	entries := make([]topicEntry, 0, len(topics))

	for index, topic := range topics {
		entries = append(entries, topicEntry{Number: index + 1, Title: topic.Title, Kind: topic.Kind, Suggested: topic.Suggested, Commits: len(topic.Commits), Start: topic.Start, End: topic.End})
	}

	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")

		return encoder.Encode(entries)
	}

	if len(entries) == 0 {
		fmt.Fprintf(out, "No commits of %s here.\n", orDash(author))

		return nil
	}

	listTopics(out, topics)

	return nil
}

func projectsCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("projects", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the projects as JSON")

	if err := flags.Parse(arguments); err != nil {
		return err
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	projects, err := client(settings).Projects()

	if err != nil {
		return err
	}

	if *asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")

		return encoder.Encode(projects)
	}

	for _, project := range projects {
		fmt.Fprintf(out, "%s  %s · %s  (%s – %s)\n", project.Code, project.Customer.Name, project.Name, orDash(project.StartsOn), orDash(project.EndsOn))
	}

	return nil
}

// extraTerms reads the terms of --extra: a JSON list of terms.
func extraTerms(path string) ([]api.Term, error) {
	asked, err := askedFile(path)

	if err != nil {
		return nil, err
	}

	terms := make([]api.Term, 0, len(asked))

	for _, term := range asked {
		terms = append(terms, term.Term)
	}

	return terms, nil
}

// askedFile reads a JSON list of terms with the words each was met beside ("contexts").
func askedFile(path string) ([]api.Asked, error) {
	content, err := os.ReadFile(path)

	if err != nil {
		return nil, err
	}

	var terms []api.Asked

	if err := json.Unmarshal(content, &terms); err != nil {
		return nil, fmt.Errorf("%s is no JSON list of terms: %w", path, err)
	}

	var kept []api.Asked

	for _, term := range terms {
		if term.Kind == "skill" {
			term.Kind = ""
		}

		if term.Kind != "" && !slices.Contains(api.Kinds, term.Kind) {
			return nil, fmt.Errorf("%s: %q has the kind %q (one of %s, or none for a skill)", path, term.Name, term.Kind, strings.Join(api.Kinds[1:], ", "))
		}

		if term.Name = strings.TrimSpace(term.Name); term.Name != "" {
			kept = append(kept, term)
		}
	}

	return kept, nil
}

// fileTasks reads the tasks of --tasks: a JSON list of titles with their dates, which may be left out.
func fileTasks(path string) ([]api.Task, error) {
	content, err := os.ReadFile(path)

	if err != nil {
		return nil, err
	}

	var tasks []api.Task

	if err := json.Unmarshal(content, &tasks); err != nil {
		return nil, fmt.Errorf("%s is no JSON list of tasks: %w", path, err)
	}

	for index := range tasks {
		task := &tasks[index]

		if task.Title = truncate(strings.TrimSpace(task.Title), 255); task.Title == "" {
			return nil, fmt.Errorf("%s: task %d has no title", path, index+1)
		}

		for _, date := range []string{task.StartedOn, task.EndedOn} {
			if _, err := time.Parse(time.DateOnly, date); date != "" && err != nil {
				return nil, fmt.Errorf("%s: %q has the date %q (use YYYY-MM-DD)", path, task.Title, date)
			}
		}
	}

	return tasks, nil
}

// withExtra adds the extra terms the scan did not find (by kind and name, case aside; a found term keeps its own data).
func withExtra(terms, extra []api.Term) []api.Term {
	known := map[string]bool{}
	key := func(term api.Term) string { return term.Kind + ":" + strings.ToLower(term.Name) }

	for _, term := range terms {
		known[key(term)] = true
	}

	for _, term := range extra {
		if !known[key(term)] {
			known[key(term)] = true
			terms = append(terms, term)
		}
	}

	return terms
}

// notesDir is Claude Code's folder when its notes are asked for (--claude-notes), else none.
func notesDir(asked bool) string {
	if !asked {
		return ""
	}

	return describe.ClaudeDir()
}

// projectDescription is what is sent as the project's description: the file given, else what the project's texts
// say (describe.Folder; CLAUDE.md with --claude-md, Claude Code's notes with --claude-notes), with the sources named; none with --no-description.
func projectDescription(folder, file string, none, claudeNotes, claudeMD bool) (describe.Description, error) {
	if none {
		return describe.Description{}, nil
	}

	if file == "" {
		return describe.Folder(folder, notesDir(claudeNotes), claudeMD), nil
	}

	content, err := os.ReadFile(file)

	if err != nil {
		return describe.Description{}, err
	}

	text := strings.TrimSpace(string(content))

	if len(text) > describe.MaxLength {
		return describe.Description{}, fmt.Errorf("%s has %d characters, at most %d are sent", file, len(text), describe.MaxLength)
	}

	return describe.Description{Text: text, Sources: []describe.Source{{Name: filepath.Base(file), Characters: len(text)}}}, nil
}

// printDescription says where the description comes from and how long it is.
func printDescription(out io.Writer, description describe.Description) {
	if description.Text == "" {
		fmt.Fprintln(out, "No description (README, the manifests' description).")

		return
	}

	var names []string

	for _, source := range description.Sources {
		names = append(names, source.Name)
	}

	fmt.Fprintf(out, "Description: %d characters from %s.\n", len(description.Text), strings.Join(names, ", "))
}

// projectTerms are what the folder's files name and, unless left out, the patterns its PHP code shows, without the
// terms the exclude setting leaves out (returned second, so a scan can say so).
func projectTerms(folder string, withPatterns bool) ([]scan.Term, []scan.Term, error) {
	terms, err := scan.Folder(folder)

	if err != nil {
		return nil, nil, err
	}

	if withPatterns {
		findings, err := patterns.Folder(folder)

		if err != nil {
			return nil, nil, err
		}

		for _, finding := range findings {
			terms = append(terms, scan.Term{Name: finding.Name, File: finding.Files[0], Evidence: finding.Evidence})
		}
	}

	return withoutExcluded(terms)
}

// withoutExcluded splits terms into those to offer and those the exclude setting leaves out.
func withoutExcluded(terms []scan.Term) ([]scan.Term, []scan.Term, error) {
	settings, err := config.Load()

	if err != nil {
		return nil, nil, err
	}

	var kept, left []scan.Term

	for _, term := range terms {
		if settings.Excluded(term.Name, term.Package) {
			left = append(left, term)
		} else {
			kept = append(kept, term)
		}
	}

	return kept, left, nil
}

// printExcluded names the terms the exclude setting left out.
func printExcluded(out io.Writer, left []scan.Term) {
	if len(left) == 0 {
		return
	}

	var names []string

	for _, term := range left {
		names = append(names, term.Name)
	}

	fmt.Fprintf(out, "Left out by your exclude setting: %s\n", strings.Join(names, ", "))
}

func printTerms(out io.Writer, terms []scan.Term) {
	var used, dev, found []string

	for _, term := range terms {
		text := term.Name

		if term.Version != "" {
			text += " " + term.Version
		}

		if term.Evidence != "" {
			found = append(found, fmt.Sprintf("%s (%s)", term.Name, term.Evidence))

			continue
		}

		if term.Dev {
			dev = append(dev, text)
		} else {
			used = append(used, text)
		}
	}

	fmt.Fprintf(out, "Found %d things this project uses:\n  %s\n", len(used), strings.Join(used, ", "))

	if len(dev) > 0 {
		fmt.Fprintf(out, "and %d for its development only:\n  %s\n", len(dev), strings.Join(dev, ", "))
	}

	if len(found) > 0 {
		noun := "patterns"

		if len(found) == 1 {
			noun = "pattern"
		}

		fmt.Fprintf(out, "and %d %s its code shows (offered unticked):\n  %s\n", len(found), noun, strings.Join(found, "\n  "))
	}
}

func send(command string, arguments []string, ask *prompt.Prompter, out io.Writer) error {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	name := flags.String("name", "", "the new project's name (add)")
	projectCode := flags.String("project", "", "the code of the project to update (update)")
	noGit := flags.Bool("no-git", false, "send no Git topics")
	author := flags.String("author", "", "whose commits become topics")
	topicsChoice := flags.String("topics", "", "the topics to send without asking")
	tasksFile := flags.String("tasks", "", "a JSON file with more tasks")
	extraFile := flags.String("extra", "", "a JSON file with more terms")
	descriptionFile := flags.String("description", "", "a text file to send as the project's description")
	noDescription := flags.Bool("no-description", false, "send no description")
	claudeMD := flags.Bool("claude-md", false, "add the project's CLAUDE.md to the description")
	claudeNotes := flags.Bool("claude-notes", false, "add the notes Claude Code keeps on the folder to the description")
	noPatterns := flags.Bool("no-patterns", false, "send no patterns read from the PHP code")
	yes := flags.Bool("yes", false, "ask nothing")
	asJSON := flags.Bool("json", false, "print the answer as JSON")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	folder, err := folderOf(flags)

	if err != nil {
		return err
	}

	var extra []api.Term

	if *extraFile != "" {
		if extra, err = extraTerms(*extraFile); err != nil {
			return err
		}
	}

	var tasks []api.Task

	if *tasksFile != "" {
		if tasks, err = fileTasks(*tasksFile); err != nil {
			return err
		}
	}

	description, err := projectDescription(folder, *descriptionFile, *noDescription, *claudeNotes, *claudeMD)

	if err != nil {
		return err
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	profilement := client(settings)
	me, err := profilement.Me()

	if err != nil {
		return err
	}

	fmt.Fprintf(out, "Signed in as %s (%s).\n\n", me.Name, me.Company.Name)
	proposal := api.Proposal{Name: filepath.Base(folder), Source: map[string]string{"tool": "profilement-cli", "version": version, "folder": filepath.Base(folder)}}

	if command == "update" {
		project, err := chooseProject(profilement, settings, folder, *projectCode, *yes, ask, out)

		if err != nil {
			return err
		}

		proposal.Project, proposal.Name = project.Code, project.Name
		settings.Projects[folder] = project.Code
	} else if *name != "" {
		proposal.Name = *name
	} else if !*yes {
		if proposal.Name, err = ask.Ask("Name of the new project", proposal.Name); err != nil {
			return err
		}
	}

	terms, left, err := projectTerms(folder, !*noPatterns)

	if err != nil {
		return err
	}

	terms = withGuessedProducts(profilement, terms)
	fmt.Fprintln(out)
	printTerms(out, terms)
	printExcluded(out, left)

	for _, term := range terms {
		proposal.Terms = append(proposal.Terms, api.Term(term))
	}

	if len(extra) > 0 {
		before := len(proposal.Terms)
		proposal.Terms = withExtra(proposal.Terms, extra)
		fmt.Fprintf(out, "and %d more from %s.\n", len(proposal.Terms)-before, *extraFile)
	}

	printDescription(out, description)
	proposal.Description = description.Text

	if !*noGit && gitlog.IsRepository(folder) {
		proposal.Source["remote"], proposal.Source["branch"] = gitlog.Remote(folder), gitlog.Branch(folder)

		if proposal.Tasks, err = chooseTopics(folder, *author, *topicsChoice, *yes, ask, out); err != nil {
			return err
		}
	}

	if len(tasks) > 0 {
		proposal.Tasks = append(proposal.Tasks, tasks...)
		fmt.Fprintf(out, "\n%d tasks from %s:\n", len(tasks), *tasksFile)

		for _, task := range tasks {
			fmt.Fprintln(out, "  "+task.Title)
		}
	}

	if !*yes {
		what := fmt.Sprintf("%d terms and %d tasks", len(proposal.Terms), len(proposal.Tasks))

		if proposal.Description != "" {
			what = fmt.Sprintf("%d terms, %d tasks and the description", len(proposal.Terms), len(proposal.Tasks))
		}

		confirmed, err := ask.Confirm(fmt.Sprintf("\nSend %s to %s?", what, settings.Server), true)

		if err != nil || !confirmed {
			fmt.Fprintln(out, "Nothing was sent.")

			return err
		}
	}

	sent, err := profilement.Send(proposal)

	if err != nil {
		return err
	}

	// Remember the project of the folder (an update's; a new project gets its code only when applied).
	if command == "update" {
		if err := settings.Save(); err != nil {
			fmt.Fprintln(out, "(The folder's project could not be remembered:", err.Error()+")")
		}
	}

	if *asJSON {
		return json.NewEncoder(out).Encode(sent)
	}

	fmt.Fprintf(out, "\nSent. Check and apply it here — nothing is added before:\n  %s\n", sent.ReviewURL)

	return nil
}

// chooseProject is the project to update: --project, else the folder's remembered one (confirmed), else a choice.
func chooseProject(profilement *api.Client, settings *config.Config, folder, code string, yes bool, ask *prompt.Prompter, out io.Writer) (*api.Project, error) {
	projects, err := profilement.Projects()

	if err != nil {
		return nil, err
	}

	if len(projects) == 0 {
		return nil, errors.New("you have no project you may change: use \"profilement add\" for a new one")
	}

	find := func(code string) *api.Project {
		for index := range projects {
			if projects[index].Code == code {
				return &projects[index]
			}
		}

		return nil
	}

	if code != "" {
		if project := find(code); project != nil {
			return project, nil
		}

		return nil, fmt.Errorf("you have no project %q that you may change", code)
	}

	remembered := find(settings.Projects[folder])

	if yes {
		if remembered == nil {
			return nil, errors.New("--yes needs --project (no project is remembered for this folder)")
		}

		return remembered, nil
	}

	fallback := ""

	for index, project := range projects {
		line := fmt.Sprintf("%3d) %s · %s", index+1, project.Customer.Name, project.Name)

		if project.StartsOn != "" || project.EndsOn != "" {
			line += fmt.Sprintf("  (%s – %s)", orDash(project.StartsOn), orDash(project.EndsOn))
		}

		fmt.Fprintln(out, line)

		if remembered != nil && project.Code == remembered.Code {
			fallback = fmt.Sprint(index + 1)
		}
	}

	for {
		answer, err := ask.Ask("Which project", fallback)

		if err != nil {
			return nil, err
		}

		chosen, err := prompt.Selection(answer, len(projects), nil)

		if err == nil && len(chosen) == 1 {
			return &projects[chosen[0]], nil
		}

		fmt.Fprintln(out, "Choose one number of the list.")
	}
}

// listTopics prints the numbered topics, the suggested ones marked *.
func listTopics(out io.Writer, topics []gitlog.Topic) {
	for index, topic := range topics {
		mark := " "

		if topic.Suggested {
			mark = "*"
		}

		commits := fmt.Sprintf("%d commits", len(topic.Commits))

		if len(topic.Commits) == 1 {
			commits = "1 commit"
		}

		period := topic.Start

		if topic.End != topic.Start {
			period += " – " + topic.End
		}

		fmt.Fprintf(out, "%3d)%s %s  (%s, %s)\n", index+1, mark, topic.Title, commits, period)
	}
}

// chooseTopics groups the author's commits into topics and asks which become tasks; preset ("1,3-5", "all", "none",
// "suggested") chooses without asking.
func chooseTopics(folder, author, preset string, yes bool, ask *prompt.Prompter, out io.Writer) ([]api.Task, error) {
	topics, author, err := offeredTopics(folder, author)

	if err != nil {
		fmt.Fprintln(out, "\nGit topics left out:", err)

		return nil, nil
	}

	if len(topics) == 0 {
		fmt.Fprintf(out, "\nNo commits of %s in the Git history.\n", orDash(author))

		return nil, nil
	}

	var suggested []int

	for index, topic := range topics {
		if topic.Suggested {
			suggested = append(suggested, index)
		}
	}

	fmt.Fprintf(out, "\nYour commits (%s) grouped into topics; only the topics you choose are sent, as tasks:\n", author)
	listTopics(out, topics)
	chosen := suggested

	if preset != "" {
		if strings.EqualFold(strings.TrimSpace(preset), "suggested") {
			preset = ""
		}

		if chosen, err = prompt.Selection(preset, len(topics), suggested); err != nil {
			return nil, fmt.Errorf("--topics: %w", err)
		}
	} else if !yes {
		for {
			answer, err := ask.Ask("Topics as tasks — numbers like 1,3-5, \"all\", \"none\"; empty: the ones marked *", "")

			if err != nil {
				return nil, err
			}

			if chosen, err = prompt.Selection(answer, len(topics), suggested); err == nil {
				break
			}

			fmt.Fprintln(out, err)
		}
	}

	tasks := make([]api.Task, 0, len(chosen))

	for _, index := range chosen {
		topic := topics[index]
		tasks = append(tasks, api.Task{Title: truncate(topic.Title, 255), StartedOn: topic.Start, EndedOn: topic.End, Commits: len(topic.Commits)})
	}

	return tasks, nil
}

func orDash(text string) string {
	if text == "" {
		return "–"
	}

	return text
}

func truncate(text string, length int) string {
	runes := []rune(text)

	if len(runes) <= length {
		return text
	}

	return string(runes[:length-1]) + "…"
}
