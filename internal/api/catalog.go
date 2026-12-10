package api

import (
	"encoding/json"
	"net/http"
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

// Lookup asks which catalog entry each term matches, with the review page's own matching; the answers come in the
// terms' order.
func (client *Client) Lookup(terms []Term) ([]LookedUp, error) {
	var all []LookedUp

	for start := 0; start < len(terms); start += maxLookup {
		chunk := terms[start:min(start+maxLookup, len(terms))]
		var answer struct {
			Terms []LookedUp `json:"terms"`
		}

		if err := client.do(http.MethodPost, "/api/v1/catalog/lookup", map[string][]Term{"terms": chunk}, &answer); err != nil {
			return nil, err
		}

		all = append(all, answer.Terms...)
	}

	return all, nil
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
