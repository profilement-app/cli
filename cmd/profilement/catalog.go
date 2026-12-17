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

	"github.com/profilement-app/cli/internal/api"
	"github.com/profilement-app/cli/internal/config"
	"github.com/profilement-app/cli/internal/scan"
)

// maxSearchResults is how many entries `catalog --search` prints (all with --json).
const maxSearchResults = 50

// currentCatalog is the catalog the token's company sees: the local copy while the server says it is current, else
// the server's, which then becomes the local copy. refresh fetches it anew.
func currentCatalog(profilement *api.Client, settings *config.Config, refresh bool) (*api.Catalog, string, error) {
	path, err := config.CatalogPath(settings.Server)

	if err != nil {
		return nil, "", err
	}

	var local *api.Catalog

	if content, err := os.ReadFile(path); err == nil && !refresh {
		var copied api.Catalog

		if json.Unmarshal(content, &copied) == nil && len(copied.Entries) > 0 {
			local = &copied
		}
	}

	etag := ""

	if local != nil {
		etag = local.ETag
	}

	fresh, err := profilement.Catalog(etag)

	if err != nil {
		return nil, path, err
	}

	if fresh == nil {
		if local == nil {
			return nil, path, errors.New("Profilement sent no catalog")
		}

		return local, path, nil
	}

	content, err := json.Marshal(fresh)

	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}

	if err == nil {
		// Written to a new file first, so a failed write never leaves half a copy.
		if err = os.WriteFile(path+".tmp", content, 0o600); err == nil {
			err = os.Rename(path+".tmp", path)
		}
	}

	if err != nil {
		return fresh, path, fmt.Errorf("the catalog could not be kept in %s: %w", path, err)
	}

	return fresh, path, nil
}

// searchResult is an entry `catalog --search --json` lists, with the labels above it.
type searchResult struct {
	api.CatalogEntry
	Place []string `json:"place,omitempty"`
}

func catalogCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("catalog", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the catalog (or the entries found) as JSON")
	search := flags.String("search", "", "list the entries whose name, translation or synonym contains this text")
	refresh := flags.Bool("refresh", false, "fetch the catalog anew instead of asking whether the local copy is current")

	if err := flags.Parse(arguments); err != nil {
		return err
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	catalog, path, err := currentCatalog(client(settings), settings, *refresh)

	if err != nil {
		return err
	}

	if *search != "" {
		var found []searchResult

		for _, entry := range catalog.Entries {
			if entry.Matches(*search) {
				found = append(found, searchResult{CatalogEntry: entry, Place: catalog.PlaceOf(entry)})
			}
		}

		if *asJSON {
			if found == nil {
				found = []searchResult{}
			}

			return printJSON(out, found)
		}

		if len(found) == 0 {
			fmt.Fprintf(out, "No entry of the catalog contains %q.\n", *search)

			return nil
		}

		for index, result := range found {
			if index == maxSearchResults {
				fmt.Fprintf(out, "… and %d more (--json lists all).\n", len(found)-maxSearchResults)

				break
			}

			fmt.Fprintln(out, describeEntry(result.CatalogEntry, result.Place))
		}

		return nil
	}

	if *asJSON {
		return printJSON(out, catalog)
	}

	counts := map[string]int{}
	own := 0

	for _, entry := range catalog.Entries {
		counts[entry.Kind+"/"+entry.Level]++

		if entry.Own {
			own++
		}
	}

	fmt.Fprintf(out, "The catalog of %s: %d entries, %d of them the company's own.\n", orDash(catalog.Company), len(catalog.Entries), own)
	fmt.Fprintf(out, "  %d skills with %d specifications, %d kinds of project, %d roles, %d industries (%d segments)\n",
		counts["skill/skill"], counts["skill/specification"], counts["classification/classification"], counts["role/role"],
		counts["industry/industry"], counts["industry/segment"])
	fmt.Fprintf(out, "Kept in %s; fetched again only when it changed.\n", path)

	return nil
}

// describeEntry is an entry in a line: its name, kind and place ("Laravel  skill · IT › Software Development › PHP
// Frameworks").
func describeEntry(entry api.CatalogEntry, place []string) string {
	line := fmt.Sprintf("%s  %s", entry.Name, entry.Kind)

	if entry.Level != entry.Kind {
		line += " " + entry.Level
	}

	if len(place) > 0 {
		line += " · " + strings.Join(place, " › ")
	}

	if entry.Own {
		line += "  (own)"
	}

	if len(entry.Synonyms) > 0 {
		line += "  [" + strings.Join(entry.Synonyms, ", ") + "]"
	}

	return line
}

func lookupCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("lookup", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the answers as JSON")
	kind := flags.String("kind", "", "the kind of the names given: skill (the default), classification, role or industry")
	extraFile := flags.String("extra", "", `a JSON file of terms, as add and update take it, each with optional "contexts"`)
	contexts := flags.String("context", "", "words the names given were met beside, comma-separated (\"npm,package.json\")")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	if *kind == "skill" {
		*kind = ""
	}

	if *kind != "" && !isKind(*kind) {
		return fmt.Errorf("--kind %q: one of %s", *kind, strings.Join(api.Kinds, ", "))
	}

	var terms []api.Asked

	for _, name := range flags.Args() {
		if name = strings.TrimSpace(name); name != "" {
			terms = append(terms, api.Asked{Term: api.Term{Name: name, Kind: *kind}, Contexts: splitList(*contexts)})
		}
	}

	if *extraFile != "" {
		extra, err := askedFile(*extraFile)

		if err != nil {
			return err
		}

		terms = append(terms, extra...)
	}

	if len(terms) == 0 {
		return errors.New("no names to look up: give names, or --extra FILE")
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	answers, err := client(settings).Lookup(terms)

	if err != nil {
		return err
	}

	if *asJSON {
		return printJSON(out, answers)
	}

	printLookup(out, terms, answers)

	return nil
}

// suggestCommand offers terms the catalog lacks for the company's list of terms: names given, a JSON file, or what
// a folder's scan finds that the catalog does not know.
func suggestCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("suggest", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the answers as JSON")
	kind := flags.String("kind", "", "the kind of the names given: skill (the default), classification, role or industry")
	contexts := flags.String("context", "", "words the names given were met beside, comma-separated (\"PostgreSQL,search\")")
	extraFile := flags.String("extra", "", `a JSON file of terms: [{"name": …, "kind": …, "contexts": […]}]`)
	scanFolder := flags.String("scan", "", "suggest what this folder's scan finds and the catalog does not know")
	project := flags.String("project", "", "the project's code or reference the suggestions come from")
	label := flags.String("label", "", "a label for people saying where they come from")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	if *kind == "skill" {
		*kind = ""
	}

	if *kind != "" && !isKind(*kind) {
		return fmt.Errorf("--kind %q: one of %s", *kind, strings.Join(api.Kinds, ", "))
	}

	var suggestions []api.Suggestion

	for _, name := range flags.Args() {
		if name = strings.TrimSpace(name); name != "" {
			suggestions = append(suggestions, api.Suggestion{Name: name, Kind: *kind, Contexts: splitList(*contexts)})
		}
	}

	if *extraFile != "" {
		extra, err := suggestionFile(*extraFile)

		if err != nil {
			return err
		}

		suggestions = append(suggestions, extra...)
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	profilement := client(settings)
	source := api.SuggestionSource{Project: *project, Label: *label}

	if *scanFolder != "" {
		folder, err := filepath.Abs(*scanFolder)

		if err != nil {
			return err
		}

		unknown, err := unknownTerms(profilement, folder)

		if err != nil {
			return err
		}

		suggestions = append(suggestions, unknown...)

		if source.Project == "" {
			source.Project = settings.Projects[folder]
		}

		if source.Label == "" {
			source.Label = filepath.Base(folder)
		}
	}

	if len(suggestions) == 0 {
		if *scanFolder != "" {
			fmt.Fprintln(out, "The catalog knows everything the scan found: nothing to suggest.")

			return nil
		}

		return errors.New("nothing to suggest: give names, --extra FILE or --scan FOLDER")
	}

	if source.Label == "" {
		source.Label = "profilement-cli " + version
	} else {
		source.Label = "profilement-cli " + version + ": " + source.Label
	}

	answers, err := profilement.Suggest(suggestions, source)

	if err != nil {
		return err
	}

	if *asJSON {
		return printJSON(out, answers)
	}

	printSuggested(out, answers)

	return nil
}

// unknownTerms are the terms a folder's scan finds that the catalog does not know (not even as a field), each with
// its package and manifest as contexts and the scan's details (the line naming it, file, homepage, description,
// version, ecosystem, how it was found).
func unknownTerms(profilement *api.Client, folder string) ([]api.Suggestion, error) {
	terms, err := scan.Folder(folder)

	if err != nil {
		return nil, err
	}

	if terms, _, err = withoutExcluded(terms); err != nil {
		return nil, err
	}

	terms = withGuessedProducts(profilement, terms)
	checked, err := checkTerms(terms)

	if err != nil {
		return nil, err
	}

	var unknown []api.Suggestion

	for _, term := range checked {
		if term.Found == nil {
			unknown = append(unknown, api.Suggestion{
				Name: term.Name, Contexts: termContexts(term.Term), Quote: term.Quote,
				File: term.File, URL: term.URL, Description: term.Description, Package: term.Package,
				Version: term.Version, Dev: term.Dev, Ecosystem: term.Ecosystem, FoundBy: term.FoundBy,
			})
		}
	}

	return unknown, nil
}

// suggestionFile reads a JSON list of suggestions.
func suggestionFile(path string) ([]api.Suggestion, error) {
	content, err := os.ReadFile(path)

	if err != nil {
		return nil, err
	}

	var read []api.Suggestion

	if err := json.Unmarshal(content, &read); err != nil {
		return nil, fmt.Errorf("%s is no JSON list of terms: %w", path, err)
	}

	var kept []api.Suggestion

	for _, suggestion := range read {
		if suggestion.Kind == "skill" {
			suggestion.Kind = ""
		}

		if suggestion.Kind != "" && !isKind(suggestion.Kind) {
			return nil, fmt.Errorf("%s: %q has the kind %q (one of %s)", path, suggestion.Name, suggestion.Kind, strings.Join(api.Kinds, ", "))
		}

		if suggestion.Name = strings.TrimSpace(suggestion.Name); suggestion.Name != "" {
			kept = append(kept, suggestion)
		}
	}

	return kept, nil
}

func splitList(list string) []string {
	var parts []string

	for _, part := range strings.Split(list, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}

	return parts
}

// printSuggested says per result what became of the suggestions.
func printSuggested(out io.Writer, answers []api.Suggested) {
	groups := map[string][]string{}

	for _, answer := range answers {
		line := answer.Name

		switch answer.Result {
		case "suggested":
			if answer.Count > 0 {
				line += " (" + metTimes(answer.Count) + ")"
			}
		case "known":
			if answer.Entry != nil && !strings.EqualFold(answer.Entry.Name, answer.Name) {
				line += " → " + answer.Entry.Name
			}
		case "excluded", "refused":
			if answer.Reason != "" {
				line += ": " + answer.Reason
			}
		}

		groups[answer.Result] = append(groups[answer.Result], line)
	}

	for _, group := range []struct{ result, title string }{
		{"created", "Added to the company's list of terms"},
		{"suggested", "Listed already, met once more"},
		{"known", "Known to the catalog, not listed"},
		{"excluded", "Left out"},
		{"refused", "Refused"},
	} {
		if lines := groups[group.result]; len(lines) > 0 {
			fmt.Fprintf(out, "%s (%d):\n  %s\n", group.title, len(lines), strings.Join(lines, "\n  "))
		}
	}
}

// metTimes says how often a term was met ("met once", "met 3 times").
func metTimes(count int) string {
	if count == 1 {
		return "met once"
	}

	return fmt.Sprintf("met %d times", count)
}

// suggestionsCommand lists the company's list of terms and what became of them: by default the terms the CLI
// suggested, since the list also holds every term of the company's job ads (more than 100,000 of them).
func suggestionsCommand(arguments []string, out io.Writer) error {
	flags := flag.NewFlagSet("suggestions", flag.ContinueOnError)
	asJSON := flags.Bool("json", false, "print the list as JSON")
	state := flags.String("state", "", "only the terms in this state: "+strings.Join(api.ListStates, ", "))
	source := flags.String("source", "cli", "only the terms from this source: "+strings.Join(api.SuggestionSources, ", ")+
		"; all for every source")
	limit := flags.Int("limit", 0, "at most this many terms, the latest first (Profilement's default 5000, at most 20000)")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	if *state != "" && !slices.Contains(api.ListStates, *state) {
		return fmt.Errorf("--state is one of %s", strings.Join(api.ListStates, ", "))
	}

	if *source == "all" {
		*source = ""
	} else if !slices.Contains(api.SuggestionSources, *source) {
		return fmt.Errorf("--source is one of %s or all", strings.Join(api.SuggestionSources, ", "))
	}

	if *limit < 0 {
		return fmt.Errorf("--limit is a number of terms")
	}

	settings, err := signedIn()

	if err != nil {
		return err
	}

	listed, err := client(settings).Suggestions(api.ListFilter{State: *state, Source: *source, Limit: *limit})

	if err != nil {
		return err
	}

	if *asJSON {
		return printJSON(out, listed)
	}

	from := "from every source"

	if *source != "" {
		from = "from " + *source
	}

	if listed.Counts != nil {
		fmt.Fprintf(out, "The company's terms %s: %d open, %d accepted, %d declined.\n", from,
			listed.Counts["open"], listed.Counts["accepted"], listed.Counts["declined"])
	}

	if len(listed.Terms) == 0 {
		fmt.Fprintln(out, "No term of the company's list fits.")

		return nil
	}

	fmt.Fprintf(out, "The company's list of terms (%d, the latest first):\n", len(listed.Terms))

	for _, term := range listed.Terms {
		line := fmt.Sprintf("  %-8s %s (%s, %s)", term.State, term.Name, kindLabel(term.Kind), metTimes(term.Count))

		switch {
		case term.State == "accepted" && term.EntryName != "":
			line += " → " + term.EntryName
		case term.State == "declined" && term.Reason != "":
			line += ": " + term.Reason
		case term.Status != "" && term.Status != term.State:
			line += ": " + term.Status
		}

		fmt.Fprintln(out, line)
	}

	return nil
}

func isKind(kind string) bool {
	for _, known := range api.Kinds {
		if known == kind {
			return true
		}
	}

	return false
}

// printLookup says which terms the catalog knows (under which name and where) and which it does not.
func printLookup(out io.Writer, terms []api.Asked, answers []api.LookedUp) {
	var known, unknown []string

	for index, answer := range answers {
		term := answer.Name

		if index < len(terms) && terms[index].Version != "" {
			term += " " + terms[index].Version
		}

		if answer.Found == nil {
			unknown = append(unknown, term)

			continue
		}

		line := term

		if !strings.EqualFold(answer.Found.Name, answer.Name) {
			line += " → " + answer.Found.Name
		}

		for _, part := range answer.Found.Parts {
			if part.Level != "version" {
				line += " › " + part.Name
			}
		}

		if len(answer.Found.Place) > 0 {
			line += "  (" + strings.Join(answer.Found.Place, " › ") + ")"
		}

		if answer.Found.Broad() {
			line += "  only as a " + answer.Found.Level + ", no " + kindLabel(answer.Kind) + " of its own"
		}

		if answer.Found.By == "context" {
			line += "  by its context"
		}

		known = append(known, line)
	}

	fmt.Fprintf(out, "Known to the catalog (%d):\n", len(known))

	for _, line := range known {
		fmt.Fprintln(out, "  "+line)
	}

	if len(unknown) > 0 {
		fmt.Fprintf(out, "Not in the catalog (%d):\n  %s\n", len(unknown), strings.Join(unknown, ", "))
	}
}

// kindLabel is a term's kind in words ("skill" for the empty kind).
func kindLabel(kind string) string {
	if kind == "" {
		return "skill"
	}

	return kind
}

// checkedTerm is a scanned term with the catalog entry it matches (`scan --catalog --json`; found is null for none).
type checkedTerm struct {
	scan.Term
	Found *api.Found `json:"found"`
}

// withGuessedProducts adds the products labelled plugins connect to ("Mollie Payments" → "Mollie"): each of a
// term's guesses the catalog knows by name as a skill (not only as a field) becomes a term of its own, beside the
// plugin, without the plugin's version. When the catalog cannot be asked, the terms stay as they are.
func withGuessedProducts(profilement *api.Client, terms []scan.Term) []scan.Term {
	have := map[string]bool{}
	var asked []api.Asked
	var from []int

	for _, term := range terms {
		have[strings.ToLower(term.Name)] = true
	}

	for index, term := range terms {
		for _, guess := range term.Guesses {
			asked = append(asked, api.Asked{Term: api.Term{Name: guess}})
			from = append(from, index)
		}
	}

	if len(asked) == 0 {
		return terms
	}

	answers, err := profilement.Lookup(asked)

	if err != nil {
		return terms
	}

	added := map[int]bool{}

	for index, answer := range answers {
		found := answer.Found

		if index >= len(from) || added[from[index]] || found == nil || found.By != "name" || found.Level != "skill" ||
			len(found.Parts) > 0 || have[strings.ToLower(found.Name)] {
			continue
		}

		plugin := terms[from[index]]
		have[strings.ToLower(found.Name)] = true
		added[from[index]] = true
		terms = append(terms, scan.Term{Name: found.Name, Package: plugin.Package, File: plugin.File, Dev: plugin.Dev})
	}

	return terms
}

// checkTerms looks the scanned terms up in the catalog.
func checkTerms(terms []scan.Term) ([]checkedTerm, error) {
	settings, err := signedIn()

	if err != nil {
		return nil, fmt.Errorf("--catalog: %w", err)
	}

	asked := make([]api.Asked, 0, len(terms))

	for _, term := range terms {
		asked = append(asked, api.Asked{Term: api.Term(term), Contexts: termContexts(term)})
	}

	profilement := client(settings)
	answers, err := profilement.Lookup(asked)

	if err != nil {
		return nil, err
	}

	checked := make([]checkedTerm, 0, len(terms))
	unknown := false

	for index, term := range terms {
		var found *api.Found

		if index < len(answers) {
			found = answers[index].Found
		}

		unknown = unknown || found == nil
		checked = append(checked, checkedTerm{Term: term, Found: found})
	}

	// The lookup finds context-bound names by the contexts sent; a server from before that is helped by the local
	// copy. Without either, they stay unknown, as the lookup answered.
	if unknown {
		if catalog, _, err := currentCatalog(profilement, settings, false); err == nil {
			byContext(catalog, checked)
		}
	}

	return checked, nil
}

// ecosystemWords are the words a package's ecosystem stands beside: its language and runtime.
var ecosystemWords = map[string][]string{
	"composer": {"PHP"}, "npm": {"Node.js", "JavaScript"}, "pip": {"Python"}, "cargo": {"Rust"}, "go": {"Go"},
	"maven": {"Java"}, "gradle": {"Java", "Kotlin"}, "nuget": {".NET", "C#"}, "rubygems": {"Ruby"},
}

// termContexts are the words a scanned term was met beside: its ecosystem, the ecosystem's language, its manifest
// and its package.
func termContexts(term scan.Term) []string {
	contexts := append([]string{term.Ecosystem}, ecosystemWords[term.Ecosystem]...)

	if term.File != "" {
		contexts = append(contexts, filepath.Base(term.File))
	}

	contexts = append(contexts, term.Package)

	return slices.DeleteFunc(contexts, func(word string) bool { return strings.TrimSpace(word) == "" })
}

// byContext finds the entries of terms the lookup doesn't know whose name the catalog takes only beside certain words
// ("concurrently" beside npm or package.json, as the English word means something else), by the scan's contexts
// (termContexts), for a server whose lookup takes no contexts yet.
func byContext(catalog *api.Catalog, checked []checkedTerm) {
	type bound struct {
		entry    api.CatalogEntry
		contexts []string
	}

	byName := map[string][]bound{}

	for _, entry := range catalog.Entries {
		for _, synonym := range entry.ContextSynonyms {
			name := strings.ToLower(strings.TrimSpace(synonym.Name))
			byName[name] = append(byName[name], bound{entry, synonym.Contexts})
		}
	}

	for index := range checked {
		term := &checked[index]

		if term.Found != nil {
			continue
		}

		words := map[string]bool{}

		for _, word := range termContexts(term.Term) {
			words[strings.ToLower(strings.TrimSpace(word))] = true
		}

	candidates:
		for _, candidate := range byName[strings.ToLower(strings.TrimSpace(term.Name))] {
			for _, context := range candidate.contexts {
				if words[strings.ToLower(strings.TrimSpace(context))] && !candidate.entry.Hidden {
					entry := candidate.entry
					term.Found = &api.Found{Kind: entry.Kind, Level: entry.Level, Code: entry.Code, Name: entry.Name,
						Place: catalog.PlaceOf(entry), By: "context", Own: entry.Own}

					break candidates
				}
			}
		}
	}
}

// printChecked says how many of the scanned terms the catalog knows, and names the others and those it knows by
// another name.
func printChecked(out io.Writer, checked []checkedTerm) {
	var unknown, renamed, broad []string

	for _, term := range checked {
		if term.Found == nil {
			unknown = append(unknown, term.Name)

			continue
		}

		if term.Found.Broad() {
			broad = append(broad, term.Name+" → "+term.Found.Name+" ("+term.Found.Level+")")

			continue
		}

		// A specification the term matched names it below its skill ("EasyAdmin" → "Symfony › EasyAdmin").
		name := term.Found.Name

		for _, part := range term.Found.Parts {
			if part.Level != "version" {
				name += " › " + part.Name
			}
		}

		if !strings.EqualFold(name, term.Name) {
			renamed = append(renamed, term.Name+" → "+name)
		}
	}

	fmt.Fprintf(out, "\nThe catalog knows %d of these %d.\n", len(checked)-len(unknown)-len(broad), len(checked))

	if len(renamed) > 0 {
		fmt.Fprintf(out, "Under another name or as a part of a skill:\n  %s\n", strings.Join(renamed, "\n  "))
	}

	if len(broad) > 0 {
		fmt.Fprintf(out, "Only as a field, no entry of their own:\n  %s\n", strings.Join(broad, "\n  "))
	}

	if len(unknown) > 0 {
		fmt.Fprintf(out, "Not in the catalog:\n  %s\n", strings.Join(unknown, ", "))
	}
}

func printJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")

	return encoder.Encode(value)
}
