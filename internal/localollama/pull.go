package localollama

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// ErrManifestChanged: what Ollama pulled isn't the manifest shown at click
// time (an unexpected blob, or no verification step).
var ErrManifestChanged = errors.New("the model changed since it was shown; nothing was kept")

// PullProgress is one download update.
type PullProgress struct {
	Done        int64         `json:"done"`
	Total       int64         `json:"total"`
	BytesPerSec float64       `json:"bytesPerSec"`
	ETA         time.Duration `json:"eta"`
	Status      string        `json:"status"`
}

// rate is a 10-second moving average of bytes per second.
type rate struct {
	t []time.Time
	n []int64
}

func newRate(now time.Time) *rate { return &rate{t: []time.Time{now}, n: []int64{0}} }

func (r *rate) add(now time.Time, done int64) {
	r.t, r.n = append(r.t, now), append(r.n, done)
	for len(r.t) > 2 && now.Sub(r.t[0]) > 10*time.Second {
		r.t, r.n = r.t[1:], r.n[1:]
	}
}

func (r *rate) bytesPerSec() float64 {
	k := len(r.t) - 1
	if k < 1 {
		return 0
	}
	dt := r.t[k].Sub(r.t[0]).Seconds()
	if dt <= 0 {
		return 0
	}
	return float64(r.n[k]-r.n[0]) / dt
}

func (r *rate) eta(done, total int64) time.Duration {
	bps := r.bytesPerSec()
	if bps <= 0 || total <= done {
		return 0
	}
	return time.Duration(float64(total-done) / bps * float64(time.Second))
}

func hasModel(ctx context.Context, client *http.Client, base, name string) bool {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/tags", nil)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return false
	}
	for _, m := range body.Models {
		if m.Name == name || strings.TrimSuffix(m.Name, ":latest") == strings.TrimSuffix(name, ":latest") {
			return true
		}
	}
	return false
}

// TagDigest is the manifest digest the local Ollama reports for name in
// /api/tags ("" if it isn't listed).
func TagDigest(ctx context.Context, client *http.Client, base, name string) string {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/tags", nil)
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var body struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return ""
	}
	for _, m := range body.Models {
		if m.Name == name {
			return m.Digest
		}
	}
	return ""
}

// Delete removes a model from the local Ollama.
func Delete(ctx context.Context, client *http.Client, base, name string) error {
	b, _ := json.Marshal(map[string]string{"model": name})
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, base+"/api/delete", strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("remove %s: %s", name, resp.Status)
	}
	return nil
}

// sha256Digest matches a real blob digest; Ollama's per-tensor format
// reports a pseudo digest ("sha256:model") instead.
var sha256Digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// perTensorDigest is the one pseudo digest Ollama's per-tensor stream
// reports (D-E14). Nothing else turns off the per-layer checks.
const perTensorDigest = "sha256:model"

// Pull asks the local Ollama to download c and checks the stream against the
// pinned manifest when it can ("pin when possible", owner 2026-12-13):
//   - classic format: every digest Ollama reports must be one of c's layers
//     (config included), and its verification step must run before success;
//     pinned is true;
//   - Ollama's per-tensor format (D-E14), which only Ollama's own signed
//     requests can see: the stream reports a pseudo digest and no
//     verification step, so Commander relies on Ollama's own per-file sha256
//     checks; pinned is false. A real digest outside the pinned set is still
//     a mismatch.
//
// On a mismatch a model that wasn't there before is deleted. A cancel keeps
// what was downloaded, so the next pull resumes.
func Pull(ctx context.Context, client *http.Client, base string, c Candidate, emit func(PullProgress)) (pinned bool, err error) {
	if !c.Pinned {
		return false, fmt.Errorf("pin %s before pulling", c.Name)
	}
	if emit == nil {
		emit = func(PullProgress) {}
	}
	want := map[string]bool{}
	for _, l := range c.Layers {
		want[strings.ToLower(l.Digest)] = true
	}
	existed := hasModel(ctx, client, base, c.Name)
	fail := func() (bool, error) {
		if !existed {
			dctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = Delete(dctx, client, base, c.Name)
		}
		return false, ErrManifestChanged
	}
	b, _ := json.Marshal(map[string]any{"model": c.Name, "stream": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/pull", strings.NewReader(string(b)))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("pull %s: %s", c.Name, resp.Status)
	}
	perTensor, realSeen := false, false
	total := c.Size()
	completed := map[string]int64{}
	verified := false
	r := newRate(time.Now())
	var lastEmit time.Time
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var ev struct {
			Status    string `json:"status"`
			Digest    string `json:"digest"`
			Total     int64  `json:"total"`
			Completed int64  `json:"completed"`
			Error     string `json:"error"`
		}
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue
		}
		if ev.Error != "" {
			return false, errors.New(ev.Error)
		}
		if ev.Digest != "" {
			dg := strings.ToLower(ev.Digest)
			switch {
			case dg == perTensorDigest:
				perTensor = true
			case !sha256Digest.MatchString(dg) || !want[dg]:
				// Fail closed: a malformed digest, or a real one outside
				// the pinned manifest.
				resp.Body.Close()
				return fail()
			default:
				realSeen = true
			}
			completed[dg] = ev.Completed
		}
		if strings.HasPrefix(ev.Status, "verifying") {
			verified = true
		}
		var done int64
		for _, n := range completed {
			done += n
		}
		now := time.Now()
		r.add(now, done)
		if ev.Status == "success" {
			// Any real blob in the stream means Ollama's verification step
			// must have run; only a purely per-tensor pull is exempt.
			if !verified && (realSeen || !perTensor) {
				return fail()
			}
			if perTensor {
				total = done // the click-time size was the classic manifest's
			}
			emit(PullProgress{Done: total, Total: total, Status: "success"})
			return !perTensor, nil
		}
		if now.Sub(lastEmit) >= 250*time.Millisecond {
			lastEmit = now
			emit(PullProgress{Done: done, Total: total, BytesPerSec: r.bytesPerSec(), ETA: r.eta(done, total), Status: ev.Status})
		}
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if err := sc.Err(); err != nil {
		return false, err
	}
	return false, fmt.Errorf("pull %s: the stream ended before success", c.Name)
}
