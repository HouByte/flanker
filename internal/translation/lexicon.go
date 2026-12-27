package translation

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed lexicon/lexicon.json
var lexiconFS embed.FS

// lexiconFile is the embedded high frequency lexicon asset.
const lexiconFile = "lexicon/lexicon.json"

// Entry is one verified high frequency term of the local lexicon.
type Entry struct {
	SourceLang  string `json:"source_lang"`
	TargetLang  string `json:"target_lang"`
	Term        string `json:"term"`
	Translation string `json:"translation"`
	Note        string `json:"note,omitempty"`
}

// Catalog is the on-disk format of the local lexicon asset.
type Catalog struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Lexicon is the read-only high frequency term table.
type Lexicon struct {
	entries map[string]Entry
}

// LoadLexicon reads one lexicon catalog from a filesystem.
func LoadLexicon(fsys fs.FS, name string) (*Lexicon, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("read lexicon %s: %w", name, err)
	}
	var catalog Catalog
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, fmt.Errorf("parse lexicon %s: %w", name, err)
	}
	if catalog.Version <= 0 {
		return nil, fmt.Errorf("lexicon %s has no version", name)
	}
	lexicon := &Lexicon{entries: make(map[string]Entry, len(catalog.Entries))}
	for _, entry := range catalog.Entries {
		if entry.SourceLang == "" || entry.TargetLang == "" || entry.Term == "" || entry.Translation == "" {
			return nil, fmt.Errorf("lexicon %s contains an incomplete entry", name)
		}
		lexicon.entries[lexiconKey(entry.SourceLang, entry.TargetLang, entry.Term)] = entry
	}
	return lexicon, nil
}

// DefaultLexicon loads the embedded high frequency lexicon.
func DefaultLexicon() (*Lexicon, error) {
	return LoadLexicon(lexiconFS, lexiconFile)
}

// Lookup returns the exact match of one term in one language pair.
func (l *Lexicon) Lookup(sourceLang, targetLang, term string) (Entry, bool) {
	if l == nil {
		return Entry{}, false
	}
	entry, ok := l.entries[lexiconKey(sourceLang, targetLang, term)]
	return entry, ok
}

// Size returns the number of entries in the lexicon.
func (l *Lexicon) Size() int {
	if l == nil {
		return 0
	}
	return len(l.entries)
}

func lexiconKey(sourceLang, targetLang, term string) string {
	return strings.ToLower(strings.TrimSpace(sourceLang)) + "|" +
		strings.ToLower(strings.TrimSpace(targetLang)) + "|" +
		strings.ToLower(strings.TrimSpace(term))
}
