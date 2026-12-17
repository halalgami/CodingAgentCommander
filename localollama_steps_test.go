package main

import (
	"fmt"
	"strings"
	"testing"
)

// The check says which step it's on, so the window can show more than
// "Checking…" for the minutes a slow Mac takes.
func TestQualifyReportsSteps(t *testing.T) {
	cases := []struct {
		name string
		caps []string
		ctx  int
		want string
	}{
		{"both", []string{"tools", "vision"}, 65536, "proxy 0/2, tools 1/2, vision 2/2"},
		{"vision only", []string{"vision"}, 65536, "proxy 0/1, vision 1/1"},
		{"small context skips tools", []string{"tools", "vision"}, 8192, "proxy 0/1, vision 1/1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := unchecked("m:1b", c.caps...)
			row.NumCtx = c.ctx
			a, _, _ := qualifyRig(t, true, true, row)
			em := &recEmit{}
			a.emitter = em
			if _, err := a.QualifyLocalModel(row.ID); err != nil {
				t.Fatal(err)
			}
			var got []string
			em.mu.Lock()
			for i, e := range em.evts {
				if e != "local-model:check-step" {
					continue
				}
				s := em.data[i].(CheckStepView)
				if s.ID != row.ID {
					t.Errorf("step for %q", s.ID)
				}
				got = append(got, fmt.Sprintf("%s %d/%d", s.Step, s.N, s.Of))
			}
			em.mu.Unlock()
			if strings.Join(got, ", ") != c.want {
				t.Fatalf("steps = %q, want %q", strings.Join(got, ", "), c.want)
			}
		})
	}
}
