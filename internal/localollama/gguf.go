package localollama

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"

	"github.com/halalgami/CodingAgentCommander/internal/ollama"
)

// ErrHeaderTooLarge: the metadata didn't end within 32 MiB (a huge
// vocabulary before the architecture keys). The fit is then "unknown".
var ErrHeaderTooLarge = errors.New("model header larger than 32 MiB")

var errShort = errors.New("short header")

// ReadGGUFHeader reads the architecture numbers from the start of a remote
// GGUF file with HTTP range requests, growing from 4 MiB to 32 MiB.
// Each further read asks only for the bytes it doesn't have yet.
func (s Sources) ReadGGUFHeader(ctx context.Context, url string) (*ollama.Arch, error) {
	var buf []byte
	for n := int64(4 << 20); n <= 32<<20; n *= 2 {
		from := int64(len(buf))
		more, err := s.readRange(ctx, url, from, n-from)
		if err != nil {
			return nil, err
		}
		buf = append(buf, more...)
		a, err := parseGGUF(buf)
		if errors.Is(err, errShort) {
			if int64(len(buf)) < n {
				return nil, fmt.Errorf("model header: file ends early")
			}
			continue
		}
		return a, err
	}
	return nil, ErrHeaderTooLarge
}

// readRange reads n bytes from offset from.
func (s Sources) readRange(ctx context.Context, url string, from, n int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+n-1))
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("model header: %s", resp.Status)
	}
	// A server that ignores Range sends the whole file from the start: skip
	// what we already have, then read only n bytes.
	if resp.StatusCode == http.StatusOK && from > 0 {
		if _, err := io.CopyN(io.Discard, resp.Body, from); err != nil {
			return nil, nil
		}
	}
	return io.ReadAll(io.LimitReader(resp.Body, n))
}

type ggufReader struct{ r *bytes.Reader }

func (g ggufReader) read(v any) error {
	if err := binary.Read(g.r, binary.LittleEndian, v); err != nil {
		return errShort
	}
	return nil
}

func (g ggufReader) str() (string, error) {
	var n uint64
	if err := g.read(&n); err != nil {
		return "", err
	}
	if n > uint64(g.r.Len()) {
		return "", errShort
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(g.r, b); err != nil {
		return "", errShort
	}
	return string(b), nil
}

var scalarSize = map[uint32]int64{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}

func (g ggufReader) scalar(t uint32) (any, error) {
	switch t {
	case 0:
		var v uint8
		err := g.read(&v) // read first: Go doesn't order int64(v) against g.read(&v) in one return
		return int64(v), err
	case 1:
		var v int8
		err := g.read(&v)
		return int64(v), err
	case 2:
		var v uint16
		err := g.read(&v)
		return int64(v), err
	case 3:
		var v int16
		err := g.read(&v)
		return int64(v), err
	case 4:
		var v uint32
		err := g.read(&v)
		return int64(v), err
	case 5:
		var v int32
		err := g.read(&v)
		return int64(v), err
	case 6:
		var v uint32
		err := g.read(&v)
		return float64(math.Float32frombits(v)), err
	case 7:
		var v uint8
		err := g.read(&v)
		return int64(v), err
	case 8:
		return g.str()
	case 10:
		var v uint64
		err := g.read(&v)
		return int64(v), err
	case 11:
		var v int64
		err := g.read(&v)
		return v, err
	case 12:
		var v float64
		err := g.read(&v)
		return v, err
	}
	return nil, fmt.Errorf("model header: unknown value type %d", t)
}

// parseGGUF reads the metadata KV section. Only numbers, the architecture
// string and numeric arrays of arch keys are kept; everything else (the
// vocabulary) is skipped without being stored.
// maxLayers bounds per-layer header arrays (head counts).
const maxLayers = 4096

func parseGGUF(b []byte) (*ollama.Arch, error) {
	g := ggufReader{bytes.NewReader(b)}
	magic := make([]byte, 4)
	if _, err := io.ReadFull(g.r, magic); err != nil || string(magic) != "GGUF" {
		return nil, fmt.Errorf("not a GGUF model file")
	}
	var version uint32
	var tensors, kvs uint64
	if err := g.read(&version); err != nil {
		return nil, err
	}
	if version < 2 || version > 3 {
		return nil, fmt.Errorf("GGUF version %d not supported", version)
	}
	if err := g.read(&tensors); err != nil {
		return nil, err
	}
	if err := g.read(&kvs); err != nil {
		return nil, err
	}
	vals := map[string]any{}
	for i := uint64(0); i < kvs; i++ {
		key, err := g.str()
		if err != nil {
			return nil, err
		}
		var t uint32
		if err := g.read(&t); err != nil {
			return nil, err
		}
		if t != 9 {
			v, err := g.scalar(t)
			if err != nil {
				return nil, err
			}
			vals[key] = v
			continue
		}
		var et uint32
		var n uint64
		if err := g.read(&et); err != nil {
			return nil, err
		}
		if err := g.read(&n); err != nil {
			return nil, err
		}
		keep := strings.HasSuffix(key, ".head_count_kv") || strings.HasSuffix(key, ".head_count")
		if keep && n > maxLayers {
			// One entry per layer; no real model has this many. Refused before
			// reading so a hostile header can't build a huge slice.
			return nil, fmt.Errorf("model header's %s array is too long (%d entries)", key, n)
		}
		if sz, fixed := scalarSize[et]; fixed && !keep {
			if n*uint64(sz) > uint64(g.r.Len()) {
				return nil, errShort
			}
			if _, err := g.r.Seek(int64(n)*sz, io.SeekCurrent); err != nil {
				return nil, errShort
			}
			continue
		}
		var arr []any
		for j := uint64(0); j < n; j++ {
			v, err := g.scalar(et)
			if err != nil {
				return nil, err
			}
			if keep {
				arr = append(arr, v)
			}
		}
		if keep {
			vals[key] = arr
		}
	}
	a := ollama.ArchFromKV(func(k string) (any, bool) { v, ok := vals[k]; return v, ok })
	if a == nil {
		return nil, fmt.Errorf("model header has no architecture numbers")
	}
	return a, nil
}
