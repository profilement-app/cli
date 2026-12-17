package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxLookup is how many terms one lookup may carry (the server's limit).
const maxLookup = 1000

// Catalog is Profilement's catalog as the token's company sees it: the global entries and its own.
type Catalog struct {
	Format   int            `json:"format"`
	Version  string         `json:"version"`
	Company  string         `json:"company"`
	Language string         `json:"language"`
	Entries  []CatalogEntry `json:"entries"`
	// ETag is the answer's ETag header, kept with a local copy to ask whether it is still current.
	ETag string `json:"etag,omitempty"`

	index map[string]CatalogEntry
}

// CatalogEntry is one entry; kind + level + code name it, parent is the code of the entry one level up (parents come
// before their children).
type CatalogEntry struct {
	Kind            string            `json:"kind"`
	Level           string            `json:"level"`
	Code            string            `json:"code"`
	Parent          string            `json:"parent,omitempty"`
	Name            string            `json:"name"`
	Translations    map[string]string `json:"translations,omitempty"`
	Synonyms        []string          `json:"synonyms,omitempty"`
	ContextSynonyms []ContextSynonym  `json:"context_synonyms,omitempty"`
	Versions        []CatalogVersion  `json:"versions,omitempty"`
	Own             bool              `json:"own,omitempty"`
	Hidden          bool              `json:"hidden,omitempty"`
}

// ContextSynonym is a synonym that counts only when one of its contexts appears near it in a text.
type ContextSynonym struct {
	Name     string   `json:"name"`
	Contexts []string `json:"contexts"`
}

// CatalogVersion is a skill's version; the server writes a plain string, or an object when it has other names.
type CatalogVersion struct {
	Name     string   `json:"name"`
	Synonyms []string `json:"synonyms,omitempty"`
}

// UnmarshalJSON reads both forms of a version.
func (version *CatalogVersion) UnmarshalJSON(content []byte) error {
	var name string

	if json.Unmarshal(content, &name) == nil {
		*version = CatalogVersion{Name: name}

		return nil
	}

	type plain CatalogVersion

	return json.Unmarshal(content, (*plain)(version))
}

// Key names an entry across the catalog's tables (a code is unique only within one).
func (entry CatalogEntry) Key() string {
	return entry.Kind + "/" + entry.Level + "/" + entry.Code
}

// Found is the catalog entry a looked-up term matches.
type Found struct {
	Kind  string `json:"kind"`
	Level string `json:"level"`
	Code  string `json:"code"`
	Name  string `json:"name"`
	// Place are the labels above the entry (domain › category › group, or sector › industry).
	Place []string `json:"place,omitempty"`
	// By says how it matched: "name", "package" or "name_without_version".
	By      string `json:"by,omitempty"`
	Version string `json:"version,omitempty"`
	// Parts are a specification or version the term falls within.
	Parts []FoundPart `json:"parts,omitempty"`
	Own   bool        `json:"own,omitempty"`
}

// Broad says the catalog knows the term only as a field: a group, category or sector it fell back to when no entry
// of the term's own level (skill, classification, role, industry) matched. It names what a project is about, but
// adds nothing to a project on the review page, which takes skills, specifications and versions.
func (found *Found) Broad() bool {
	return found != nil && (found.Level == "group" || found.Level == "category" || found.Level == "sector")
}

// FoundPart is a specification or version below the entry found.
type FoundPart struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Name  string `json:"name"`
}

// LookedUp is the answer for one term: what the catalog has for it, nil when nothing.
type LookedUp struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Found *Found `json:"found"`
}

// Catalog fetches the catalog; with the ETag of a local copy it returns nil (and no error) while that copy is current.
func (client *Client) Catalog(etag string) (*Catalog, error) {
	headers := map[string]string{}

	if etag != "" {
		headers["If-None-Match"] = etag
	}

	response, content, err := client.request(http.MethodGet, "/api/v1/catalog", nil, headers, 256<<20)

	if err != nil {
		return nil, err
	}

	if response.StatusCode == http.StatusNotModified {
		return nil, nil
	}

	if response.StatusCode >= 300 {
		return nil, failure(response.StatusCode, content)
	}

	var catalog Catalog

	if err := json.Unmarshal(content, &catalog); err != nil {
		return nil, err
	}

	catalog.ETag = response.Header.Get("ETag")

	if catalog.ETag == "" && catalog.Version != "" {
		catalog.ETag = `"` + catalog.Version + `"`
	}

	return &catalog, nil
}

// Asked is a term to look up with the words it was met beside (its ecosystem, language, manifest, package): a name
// the catalog takes only beside certain words ("concurrently" beside npm) is found when one of them is among these.
type Asked struct {
	Term
	// Contexts: at most 20, each up to 120 characters (Lookup cuts them).
	Contexts []string `json:"contexts,omitempty"`
}

// Lookup asks which catalog entry each term matches, with the review page's own matching; the answers come in the
// terms' order.
func (client *Client) Lookup(terms []Asked) ([]LookedUp, error) {
	var all []LookedUp

	for start := 0; start < len(terms); start += maxLookup {
		chunk := append([]Asked(nil), terms[start:min(start+maxLookup, len(terms))]...)

		for index := range chunk {
			chunk[index].Contexts = fitContexts(chunk[index].Contexts)
		}

		var answer struct {
			Terms []LookedUp `json:"terms"`
		}

		if err := client.do(http.MethodPost, "/api/v1/catalog/lookup", map[string][]Asked{"terms": chunk}, &answer); err != nil {
			return nil, err
		}

		all = append(all, answer.Terms...)
	}

	return all, nil
}

// Suggestion is a term the catalog lacks, offered for the company's list of terms (where its place is found later).
type Suggestion struct {
	Name string `json:"name"`
	// Kind is skill (empty), classification, role or industry.
	Kind string `json:"kind,omitempty"`
	// Contexts are words it was met beside (its product, package, ecosystem): at most 20, each up to 120 characters.
	Contexts []string `json:"contexts,omitempty"`
	// Quote is the line naming it (a manifest line, a code pattern's evidence): at most 500 characters.
	Quote string `json:"quote,omitempty"`
	// File is where it was found, relative to the project's folder, or a glob ("*.sh"): at most 255.
	File string `json:"file,omitempty"`
	// URL is its homepage or repository: at most 500.
	URL string `json:"url,omitempty"`
	// Description is its package's own description: at most 1000.
	Description string `json:"description,omitempty"`
	// Package (at most 255) and Version (at most 64) are what it was found by.
	Package string `json:"package,omitempty"`
	Version string `json:"version,omitempty"`
	// Dev is true when only development needs it.
	Dev bool `json:"dev,omitempty"`
	// Ecosystem (composer, npm …) and FoundBy (dependency, config-file …): at most 32 each.
	Ecosystem string `json:"ecosystem,omitempty"`
	FoundBy   string `json:"found_by,omitempty"`
}

// fitted keeps a suggestion's details within the API's limits, which answers 422 for the whole request otherwise; a
// value too long is cut, and a version, ecosystem or way found too long (no such thing is that long) left out.
func (suggestion Suggestion) fitted() Suggestion {
	suggestion.Contexts = fitContexts(suggestion.Contexts)
	suggestion.Quote = cut(suggestion.Quote, 500)
	suggestion.File = cut(suggestion.File, 255)
	suggestion.Description = cut(suggestion.Description, 1000)
	suggestion.Package = cut(suggestion.Package, 255)

	// A URL cut in the middle leads elsewhere.
	if len([]rune(suggestion.URL)) > 500 {
		suggestion.URL = ""
	}

	suggestion.Version = whole(suggestion.Version, 64)
	suggestion.Ecosystem = whole(suggestion.Ecosystem, 32)
	suggestion.FoundBy = whole(suggestion.FoundBy, 32)

	return suggestion
}

// whole is a trimmed value if it has at most limit characters, else empty: a cut version names another one.
func whole(value string, limit int) string {
	if value = strings.TrimSpace(value); len([]rune(value)) > limit {
		return ""
	}

	return value
}

// cut is a text trimmed and cut to at most limit characters, ending in "…" when cut.
func cut(text string, limit int) string {
	text = strings.TrimSpace(text)

	if runes := []rune(text); len(runes) > limit {
		return strings.TrimSpace(string(runes[:limit-1])) + "…"
	}

	return text
}

// SuggestionSource says where suggestions come from: a project's code or reference and a label for people.
type SuggestionSource struct {
	Project string `json:"project,omitempty"`
	Label   string `json:"label,omitempty"`
}

// Suggested is the answer for one suggestion: created, suggested (listed already, met once more), known (the
// catalog knows it: Entry), excluded (a term left out: Reason) or refused.
type Suggested struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Result string `json:"result"`
	Code   string `json:"code,omitempty"`
	Count  int    `json:"count,omitempty"`
	Status string `json:"status,omitempty"`
	Entry  *Found `json:"entry,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ListedTerm is a term on the company's list: open, accepted (placed, Entry "<kind>:<level>:<code>") or declined.
type ListedTerm struct {
	Code      string `json:"code"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
	State     string `json:"state"`
	Status    string `json:"status,omitempty"`
	Outcome   string `json:"outcome,omitempty"`
	Entry     string `json:"entry,omitempty"`
	EntryName string `json:"entryName,omitempty"`
	Reason    string `json:"reason,omitempty"`
	FirstSeen string `json:"firstSeen,omitempty"`
	LastSeen  string `json:"lastSeen,omitempty"`
}

const (
	maxContexts      = 20
	maxContextLength = 120
)

// Suggest offers terms for the company's list of terms, in chunks of at most 1000, and answers per term.
func (client *Client) Suggest(suggestions []Suggestion, source SuggestionSource) ([]Suggested, error) {
	var all []Suggested

	for index := range suggestions {
		suggestions[index] = suggestions[index].fitted()
	}

	for start := 0; start < len(suggestions); start += maxLookup {
		chunk := suggestions[start:min(start+maxLookup, len(suggestions))]
		var answer struct {
			Terms []Suggested `json:"terms"`
		}
		body := struct {
			Terms  []Suggestion     `json:"terms"`
			Source SuggestionSource `json:"source"`
		}{chunk, source}

		if err := client.do(http.MethodPost, "/api/v1/catalog/suggestions", body, &answer); err != nil {
			return nil, err
		}

		all = append(all, answer.Terms...)
	}

	return all, nil
}

// fitContexts keeps contexts within the API's limits: no empty or repeated word, each cut to 120 characters, at most 20.
func fitContexts(contexts []string) []string {
	var kept []string
	seen := map[string]bool{}

	for _, context := range contexts {
		context = strings.TrimSpace(context)

		if runes := []rune(context); len(runes) > maxContextLength {
			context = string(runes[:maxContextLength])
		}

		if context == "" || seen[strings.ToLower(context)] || len(kept) == maxContexts {
			continue
		}

		seen[strings.ToLower(context)] = true
		kept = append(kept, context)
	}

	return kept
}

// ListFilter picks terms of the company's list: by state (open, accepted, declined), by source (cli, job,
// suggestion, catalog) and at most Limit of them (the server's default is 5000, its most 20000). Empty values
// leave the choice to the server.
type ListFilter struct {
	State  string
	Source string
	Limit  int
}

// ListStates are the states a term of the company's list can be in, and SuggestionSources where its terms come
// from: the CLI, job ads, suggestions in Profilement and the catalog.
var (
	ListStates        = []string{"open", "accepted", "declined"}
	SuggestionSources = []string{"cli", "job", "suggestion", "catalog"}
)

// TermList is a part of the company's list of terms, the latest first, with the counts per state of all its
// terms from the same source.
type TermList struct {
	Counts map[string]int `json:"counts"`
	Terms  []ListedTerm   `json:"terms"`
}

// Suggestions is the part of the company's list of terms the filter picks, the latest first.
func (client *Client) Suggestions(filter ListFilter) (TermList, error) {
	var answer TermList
	query := url.Values{}

	if filter.State != "" {
		query.Set("state", filter.State)
	}

	if filter.Source != "" {
		query.Set("source", filter.Source)
	}

	if filter.Limit > 0 {
		query.Set("limit", strconv.Itoa(filter.Limit))
	}

	path := "/api/v1/catalog/suggestions"

	if len(query) > 0 {
		path += "?" + query.Encode()
	}

	// The company's list holds every term of its job ads and projects: 20,000 terms are beyond 10 MB.
	if err := client.doWithin(http.MethodGet, path, nil, &answer, 256<<20); err != nil {
		return TermList{}, err
	}

	return answer, nil
}

// levels are each kind's levels, top first: an entry's parent is on the level above its own.
var levels = map[string][]string{
	"skill":          {"domain", "category", "group", "skill", "specification"},
	"classification": {"domain", "category", "group", "classification"},
	"role":           {"domain", "category", "group", "role"},
	"industry":       {"sector", "industry", "segment"},
}

// PlaceOf is the labels above an entry, following its parents (domain › category › group, or sector › industry).
func (catalog *Catalog) PlaceOf(entry CatalogEntry) []string {
	if catalog.index == nil {
		catalog.index = map[string]CatalogEntry{}

		for _, other := range catalog.Entries {
			catalog.index[other.Key()] = other
		}
	}

	var place []string

	for current := entry; current.Parent != "" && len(place) < 10; {
		above, ok := catalog.index[current.Kind+"/"+levelAbove(current.Kind, current.Level)+"/"+current.Parent]

		if !ok {
			break
		}

		place = append([]string{above.Name}, place...)
		current = above
	}

	return place
}

// levelAbove is the level of an entry's parent, empty for a top level or an unknown one.
func levelAbove(kind, level string) string {
	for index, name := range levels[kind] {
		if name == level && index > 0 {
			return levels[kind][index-1]
		}
	}

	return ""
}

// Matches says whether a text is part of an entry's name, a translation or a synonym (case aside).
func (entry CatalogEntry) Matches(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	names := append([]string{entry.Name}, entry.Synonyms...)

	for _, translation := range entry.Translations {
		names = append(names, translation)
	}

	for _, name := range names {
		if strings.Contains(strings.ToLower(name), text) {
			return true
		}
	}

	return false
}
