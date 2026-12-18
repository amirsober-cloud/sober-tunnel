package manage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type source struct {
	name   string
	client *http.Client
}

type assetDownloader struct {
	routes        []source
	idle, backoff time.Duration
	limit         int64
	logf          func(string)
}

func verifyChecksum(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, want) {
		return fmt.Errorf("checksum mismatch — expected %s, got %s", want, got)
	}
	return nil
}

// fetch owns a unique staging file. Only a failed transfer leaves a resumable
// prefix, keyed by the digest from the signed manifest. Neither filename is
// discoverable by Install From A File.
func (d assetDownloader) fetch(ctx context.Context, dir, url, asset, want string) (string, error) {
	if sum, err := hex.DecodeString(want); err != nil || len(sum) != sha256.Size {
		return "", errors.New("invalid release checksum")
	}
	if len(d.routes) == 0 {
		return "", errors.New("no download route")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".sober-download-*")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if err = f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	partial := filepath.Join(dir, "."+asset+"."+want+".part")
	// Claim the previous transfer without sharing writable files between updaters.
	if fi, statErr := os.Lstat(partial); statErr == nil && fi.Mode().IsRegular() && fi.Size() > 0 && fi.Size() < d.limit {
		if err := os.Rename(partial, path); err != nil && !os.IsNotExist(err) {
			os.Remove(path)
			return "", err
		}
	}
	keep := false
	defer func() {
		if !keep {
			os.Remove(path)
		}
	}()
	const attempts = 6
	for i := 0; i < attempts; i++ {
		if i > 0 {
			delay := d.backoff << (i - 1)
			d.logf(fmt.Sprintf("Download interrupted (%v). Retrying in %s.", err, delay))
			select {
			case <-ctx.Done():
			case <-time.After(delay):
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		info, e := os.Stat(path)
		if e != nil {
			return "", e
		}
		route := d.routes[i%len(d.routes)]
		d.logf(fmt.Sprintf("Downloading %s via %s (attempt %d/%d, offset %d bytes)", asset, route.name, i+1, attempts, info.Size()))
		retry, e := d.transfer(ctx, route.client, url, path, info.Size())
		if e == nil {
			if e = verifyChecksum(path, want); e == nil {
				keep = true
				return path, nil
			}
			// A bad prefix may have survived an earlier interruption. Never
			// install it or keep it for the next update.
			if info.Size() == 0 {
				return "", e
			}
			if clear := os.Truncate(path, 0); clear != nil {
				return "", clear
			}
			retry = true
		}
		if !retry {
			return "", e
		}
		err = e
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
	}
	if fi, e := os.Stat(path); e == nil && fi.Size() > 0 && os.Rename(path, partial) == nil {
		d.logf("Partial download saved for the next update attempt.")
	}
	return "", err
}

// The parent bounds total time. The watchdog covers headers and idle reads,
// resetting on each chunk even when an entire transfer takes many minutes.
func (d assetDownloader) transfer(parent context.Context, c *http.Client, url, path string, offset int64) (bool, error) {
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	timer := time.AfterFunc(d.idle, func() { cancel(fmt.Errorf("no download progress for %s", d.idle)) })
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := c.Do(req)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return true, cause
		}
		// Redirect URLs can contain signed credentials.
		return true, errors.New("release request failed")
	}
	defer resp.Body.Close()
	timer.Reset(d.idle)
	total := resp.ContentLength
	switch resp.StatusCode {
	case http.StatusOK:
		offset = 0 // The endpoint may ignore Range. Replace, never append.
	case http.StatusPartialContent:
		var start, end int64
		raw := resp.Header.Get("Content-Range")
		_, scanErr := fmt.Sscanf(raw, "bytes %d-%d/%d", &start, &end, &total)
		if scanErr != nil || raw != fmt.Sprintf("bytes %d-%d/%d", start, end, total) || start != offset || end < start || end >= total ||
			(resp.ContentLength >= 0 && resp.ContentLength != end-start+1) {
			return false, errors.New("invalid release byte range")
		}
	case http.StatusRequestedRangeNotSatisfiable:
		if offset == 0 {
			return false, errors.New("unexpected range rejection")
		}
		if err := os.Truncate(path, 0); err != nil {
			return false, err
		}
		return true, errors.New("server rejected resume, restarting download")
	default:
		code := resp.StatusCode
		return code == 408 || code == 429 || code >= 500 || len(d.routes) > 1, fmt.Errorf("HTTP status %d", code)
	}
	if total > d.limit {
		return false, errors.New("release exceeds size limit")
	}
	flags := os.O_WRONLY | os.O_APPEND
	if offset == 0 {
		flags = os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0600)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	last := -1
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(d.idle)
			offset += int64(n)
			if offset > d.limit || total >= 0 && offset > total {
				return false, errors.New("unexpected release length")
			}
			if _, err = f.Write(buf[:n]); err != nil {
				return false, err
			}
			if total > 0 {
				pct := int(offset * 100 / total)
				if pct/10 > last {
					last = pct / 10
					d.logf(fmt.Sprintf("Downloaded %d%% (%.1f of %.1f MiB)", pct, float64(offset)/(1<<20), float64(total)/(1<<20)))
				}
			} else if mib := int(offset >> 20); mib > last {
				last = mib
				d.logf(fmt.Sprintf("Downloaded %.1f MiB", float64(offset)/(1<<20)))
			}
		}
		if readErr != nil {
			if cause := context.Cause(ctx); cause != nil {
				return true, cause
			}
			if readErr != io.EOF {
				return true, readErr
			}
			if total >= 0 && offset != total {
				return true, io.ErrUnexpectedEOF
			}
			return false, f.Close()
		}
	}
}
