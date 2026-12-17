package deps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// DownloadVerified streams url to dst, hashing the bytes as they are written,
// and fails unless the sha256 is wantSHA256 and no more than wantSize bytes
// arrived. On any failure dst is removed: a file that didn't verify is never
// left where an installer could pick it up.
//
// onBytes (optional) gets (done, total) as bytes arrive; total is wantSize.
// log (optional) gets human-readable lines for an install log.
func DownloadVerified(ctx context.Context, client *http.Client, url, dst, wantSHA256 string, wantSize int64,
	onBytes func(done, total int64), log func(string, ...any)) (err error) {
	if client == nil {
		client = http.DefaultClient
	}
	if log == nil {
		log = func(string, ...any) {}
	}
	defer func() {
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %s", url, resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	// One byte over the limit is enough to know it's too big.
	body := io.LimitReader(resp.Body, wantSize+1)
	var done int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			done += int64(n)
			if done > wantSize {
				return fmt.Errorf("download %s: larger than the expected %d bytes", url, wantSize)
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			sum.Write(buf[:n])
			if onBytes != nil {
				onBytes(done, wantSize)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("download %s: %w", url, rerr)
		}
	}
	if err := f.Close(); err != nil {
		return err
	}
	if got := hex.EncodeToString(sum.Sum(nil)); !strings.EqualFold(got, wantSHA256) {
		return fmt.Errorf("checksum mismatch for %s: got %s, expected %s", filepath.Base(dst), got, wantSHA256)
	}
	log("checksum ok (sha256 %s)", wantSHA256)
	return nil
}
