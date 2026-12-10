package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
	extraFile := flags.String("extra", "", "a JSON file of terms, as add and update take it")

	if err := parseInterspersed(flags, arguments); err != nil {
		return err
	}

	if *kind == "skill" {
		*kind = ""
	}

	if *kind != "" && !isKind(*kind) {
		return fmt.Errorf("--kind %q: one of %s", *kind, strings.Join(api.Kinds, ", "))
	}

	var terms []api.Term

	for _, name := range flags.Args() {
		if name = strings.TrimSpace(name); name != "" {
			terms = append(terms, api.Term{Name: name, Kind: *kind})
		}
	}

	if *extraFile != "" {
		extra, err := extraTerms(*extraFile)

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

func isKind(kind string) bool {
	for _, known := range api.Kinds {
		if known == kind {
			return true
		}
	}

	return false
}

// printLookup says which terms the catalog knows (under which name and where) and which it does not.
func printLookup(out io.Writer, terms []api.Term, answers []api.LookedUp) {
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
	var asked []api.Term
	var from []int

	for _, term := range terms {
		have[strings.ToLower(term.Name)] = true
	}

	for index, term := range terms {
		for _, guess := range term.Guesses {
			asked = append(asked, api.Term{Name: guess})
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

	asked := make([]api.Term, 0, len(terms))

	for _, term := range terms {
		asked = append(asked, api.Term(term))
	}

	answers, err := client(settings).Lookup(asked)

	if err != nil {
		return nil, err
	}

	checked := make([]checkedTerm, 0, len(terms))

	for index, term := range terms {
		var found *api.Found

		if index < len(answers) {
			found = answers[index].Found
		}

		checked = append(checked, checkedTerm{Term: term, Found: found})
	}

	return checked, nil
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
