package localollama

import "github.com/halalgami/CodingAgentCommander/internal/ollama"

// Context choices (Global Constraints) and the minimum for a session model.
var ContextChoices = []int{8192, 16384, 32768, 65536, 131072}

const (
	SessionMinContext = 65536
	SessionMaxDefault = 131072
	HelperContext     = 8192
	gib               = int64(1 << 30)
)

// CtxChoice is one offered context size with its memory need.
type CtxChoice struct {
	Tokens int   `json:"tokens"`
	Need   int64 `json:"need"`
	Fits   bool  `json:"fits"`
}

// Fit is the memory and disk check for one candidate at one context.
type Fit struct {
	Weights   int64       `json:"weights"`
	Projector int64       `json:"projector"`
	KV        int64       `json:"kv"`
	Need      int64       `json:"need"`
	Budget    int64       `json:"budget"`
	DiskNeed  int64       `json:"diskNeed"`
	DiskFree  int64       `json:"diskFree"`
	Fits      bool        `json:"fits"`
	DiskOK    bool        `json:"diskOk"`
	Known     bool        `json:"known"`
	Platform  string      `json:"platform"`
	Contexts  []CtxChoice `json:"contexts"`
}

func kvBytes(a *ollama.Arch, ctx int) int64 {
	return int64(ctx) * int64(a.KVSum) * int64(a.KeyLen+a.ValLen) * 2
}

func need(weights, proj, kv int64) int64 {
	n := weights + proj + kv + gib
	if proj > 0 {
		n += gib
	}
	return n
}

// Estimate applies the fit rule: weights + projector + KV(ctx) + 1 GiB (+1 GiB
// more with a projector) within the budget; disk needs every layer + 2 GiB.
// Without the architecture numbers (a == nil) the fit is unknown.
func Estimate(c Candidate, a *ollama.Arch, budget, diskFree int64, platform string, ctx int) Fit {
	f := Fit{Budget: budget, DiskFree: diskFree, Platform: platform, Known: a != nil && budget > 0}
	for _, l := range c.Layers {
		switch l.Kind {
		case "model":
			f.Weights += l.Size
		case "projector":
			f.Projector += l.Size
		}
	}
	f.DiskNeed = c.Size() + 2*gib
	f.DiskOK = diskFree >= f.DiskNeed
	if a == nil {
		return f
	}
	f.KV = kvBytes(a, ctx)
	f.Need = need(f.Weights, f.Projector, f.KV)
	f.Fits = f.Known && platform == "ok" && f.Need <= budget
	choices := ContextChoices
	if a.CtxLen > 0 && a.CtxLen < ContextChoices[0] {
		// Trained for less than the smallest choice: offer what it has.
		choices = []int{a.CtxLen}
	}
	for _, t := range choices {
		if a.CtxLen > 0 && t > a.CtxLen {
			continue
		}
		n := need(f.Weights, f.Projector, kvBytes(a, t))
		f.Contexts = append(f.Contexts, CtxChoice{Tokens: t, Need: n, Fits: platform == "ok" && budget > 0 && n <= budget})
	}
	return f
}

// DefaultContext picks the context offered first: for a session the largest
// fitting choice up to 131,072 (0 when even 65,536 doesn't fit or isn't
// offered); for a helper 8,192 (0 if that doesn't fit). With an unknown fit,
// 65,536 (sessions) or 8,192 (helpers) when the model was trained for it.
func DefaultContext(f Fit, session bool) int {
	if !f.Known {
		if session {
			return SessionMinContext
		}
		return HelperContext
	}
	if !session {
		for _, c := range f.Contexts {
			if c.Tokens == HelperContext && c.Fits {
				return HelperContext
			}
		}
		return 0
	}
	best := 0
	for _, c := range f.Contexts {
		if c.Fits && c.Tokens >= SessionMinContext && c.Tokens <= SessionMaxDefault && c.Tokens > best {
			best = c.Tokens
		}
	}
	return best
}

// JointFit checks a local session model and a local helper loaded together.
func JointFit(a, b Fit) (needBytes, budget int64, ok bool) {
	needBytes = a.Need + b.Need - gib // one shared overhead
	return needBytes, a.Budget, a.Known && b.Known && needBytes <= a.Budget
}

// KVPerToken is the KV cache one token of context costs (bytes, f16).
func KVPerToken(a *ollama.Arch) int64 {
	if a == nil {
		return 0
	}
	return int64(a.KVSum) * int64(a.KeyLen+a.ValLen) * 2
}
