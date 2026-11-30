package dochelper

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// ErrCorrupt marks a stored file that exists but cannot be decoded.
var ErrCorrupt = errors.New("doc-helper store: corrupt file")

// mu serialises every read-modify-write in Add (all paths, all actions).
var mu sync.Mutex

// Record is one saved helper result.
type Record struct {
	Action     string          `json:"action"`
	ModelID    string          `json:"modelId"`
	ModelLabel string          `json:"modelLabel"`
	DocHash    string          `json:"docHash"`
	Question   string          `json:"question,omitempty"`
	Created    int64           `json:"created"`
	Result     json.RawMessage `json:"result"`
}

// File is everything saved for one document. Asks are newest first.
type File struct {
	Path    string   `json:"path"`
	Summary *Record  `json:"summary"`
	Caveats *Record  `json:"caveats"`
	Asks    []Record `json:"asks"`
}

// Store keeps one JSON file per document under Dir.
type Store struct{ Dir string }

// DefaultDir is ~/.config/commander/doc-helper (the app's ~/.config
// convention; see internal/config/paths.go).
func DefaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".config", "commander", "doc-helper")
	}
	return filepath.Join(home, ".config", "commander", "doc-helper")
}

func (s Store) file(absPath string) string {
	return filepath.Join(s.Dir, Hash(absPath)+".json")
}

// Load returns the saved file for absPath; a missing file is an empty File.
func (s Store) Load(absPath string) (File, error) {
	b, err := os.ReadFile(s.file(absPath))
	if errors.Is(err, os.ErrNotExist) {
		return File{Path: absPath, Asks: []Record{}}, nil
	}
	if err != nil {
		return File{Path: absPath}, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return File{Path: absPath}, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	f.Path = absPath
	if f.Asks == nil {
		f.Asks = []Record{}
	}
	return f, nil
}

// Add saves r: Summary and Caveats are replaced, Ask is prepended and capped.
func (s Store) Add(absPath string, r Record) error {
	mu.Lock()
	defer mu.Unlock()
	f, err := s.Load(absPath)
	if errors.Is(err, ErrCorrupt) {
		f, err = File{Path: absPath}, nil // overwrite a corrupt file
	}
	if err != nil {
		return err
	}
	switch r.Action {
	case ActionSummary:
		f.Summary = &r
	case ActionCaveats:
		f.Caveats = &r
	case ActionAsk:
		f.Asks = append([]Record{r}, f.Asks...)
		if len(f.Asks) > MaxAsks {
			f.Asks = f.Asks[:MaxAsks]
		}
	default:
		return fmt.Errorf("unknown action %q", r.Action)
	}
	if f.Asks == nil {
		f.Asks = []Record{}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(s.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(name, 0o600)
	}
	if werr == nil {
		werr = os.Rename(name, s.file(absPath))
	}
	if werr != nil {
		os.Remove(name)
	}
	return werr
}
