package dochelper

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func rec(action, q string, n int) Record {
	return Record{Action: action, ModelID: "m", ModelLabel: "M", DocHash: "h", Question: q,
		Created: int64(n), Result: json.RawMessage(fmt.Sprintf(`{"n":%d}`, n))}
}

func TestStoreRoundTrip(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "dh")}
	if err := s.Add("/a/b.md", rec(ActionSummary, "", 1)); err != nil {
		t.Fatal(err)
	}
	f, err := s.Load("/a/b.md")
	if err != nil {
		t.Fatal(err)
	}
	if f.Path != "/a/b.md" || f.Summary == nil || f.Summary.Created != 1 || f.Caveats != nil {
		t.Fatalf("%+v", f)
	}
}

func TestStoreKeepsLatestSummary(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for i, a := range []string{ActionSummary, ActionSummary, ActionCaveats, ActionCaveats} {
		if err := s.Add("/p", rec(a, "", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	f, err := s.Load("/p")
	if err != nil {
		t.Fatal(err)
	}
	if f.Summary.Created != 2 || f.Caveats.Created != 4 {
		t.Fatalf("%+v %+v", f.Summary, f.Caveats)
	}
}

func TestStoreCapsAsksAt20NewestFirst(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	for i := 1; i <= 25; i++ {
		if err := s.Add("/p", rec(ActionAsk, "q", i)); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := s.Load("/p")
	if len(f.Asks) != MaxAsks || f.Asks[0].Created != 25 || f.Asks[19].Created != 6 {
		t.Fatalf("len %d first %d", len(f.Asks), f.Asks[0].Created)
	}
}

func TestStorePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("posix modes")
	}
	dir := filepath.Join(t.TempDir(), "dh")
	s := Store{Dir: dir}
	if err := s.Add("/p", rec(ActionSummary, "", 1)); err != nil {
		t.Fatal(err)
	}
	di, _ := os.Stat(dir)
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir %v", di.Mode().Perm())
	}
	fi, err := os.Stat(filepath.Join(dir, Hash("/p")+".json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file %v %v", fi, err)
	}
	es, _ := os.ReadDir(dir)
	if len(es) != 1 {
		t.Fatalf("temp files left: %v", es)
	}
}

func TestStoreLoadMissingIsEmpty(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "none")}
	f, err := s.Load("/nope")
	if err != nil || f.Summary != nil || f.Caveats != nil || len(f.Asks) != 0 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestStoreConcurrentAddsAllSurvive(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for _, a := range []string{ActionSummary, ActionCaveats, ActionAsk} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.Add("/p", rec(a, "q", 1))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := s.Load("/p")
	if err != nil || f.Summary == nil || f.Caveats == nil || len(f.Asks) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestStoreAddOverwritesCorruptFile(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(s.Dir, Hash("/p")+".json"), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("/p"); err == nil {
		t.Fatal("Load should report corrupt file")
	}
	if err := s.Add("/p", rec(ActionSummary, "", 1)); err != nil {
		t.Fatal(err)
	}
	f, err := s.Load("/p")
	if err != nil || f.Summary == nil {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestStoreAsksNeverNull(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Add("/p", rec(ActionSummary, "", 1)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, Hash("/p")+".json"))
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	if string(m["asks"]) != "[]" {
		t.Fatalf("asks: %s", m["asks"])
	}
	f, _ := s.Load("/p")
	if f.Asks == nil {
		t.Fatal("loaded Asks nil")
	}
}
