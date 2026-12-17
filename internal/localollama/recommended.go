package localollama

// Rec is one recommended local model (filled in Task 16, from measured
// qualification results).
type Rec struct {
	Name   string `json:"name"` // Ollama library name; digests are read at click time
	Role   string `json:"role"` // session | helper
	Why    string `json:"why"`
	MinRAM int64  `json:"minRam"` // smallest budget it fits
}

// recommended holds only models qualified on a real Mac (Phase D Task 16,
// D-E13, 2026-12-13, Ollama 0.40.21 on an M3 Pro). MinRAM is the memory need
// the fit check computed at the context shown: the helper at 8,192 tokens,
// the session model at 65,536 (the session minimum).
var recommended = []Rec{
	{Name: "gemma3:4b", Role: "helper", MinRAM: 6638597728,
		Why: "Image helper: read the test image; 3.4 GB"},
	{Name: "qwen3.5:9b", Role: "session", MinRAM: 17288232192,
		Why: "Session model: passed the tool round trip; trained for 262,144 tokens; about 7.6 GB (Ollama's newer format)"},
}

// Recommended lists the models that fit this machine's budget.
func Recommended(budget int64, platform string) []Rec {
	if platform != "ok" {
		return nil
	}
	var out []Rec
	for _, r := range recommended {
		if r.MinRAM <= budget {
			out = append(out, r)
		}
	}
	return out
}
