package manage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const samplePayload = "abcdefghij"

var sampleDigest = fmt.Sprintf("%x", sha256.Sum256([]byte(samplePayload)))

func testDownloader(t *testing.T, handler http.HandlerFunc) (assetDownloader, string) {
	t.Helper()
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return assetDownloader{routes: []source{{"test", s.Client()}}, idle: time.Second, limit: 100, logf: func(string) {}}, s.URL
}

func TestDownloadRecovery(t *testing.T) {
	for _, mode := range []string{"resume", "ignored", "rejected", "bad-prefix", "transient", "later-run"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			d, url := testDownloader(t, func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				if n == 1 {
					if mode == "transient" {
						w.WriteHeader(503)
						return
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Length", "10")
					if mode == "bad-prefix" {
						io.WriteString(w, "xxxx")
					} else {
						io.WriteString(w, "abcd")
					}
					return
				}
				if mode == "later-run" && n <= 6 {
					w.WriteHeader(503)
					return
				}
				if mode == "transient" || n == 3 {
					if r.Header.Get("Range") != "" {
						t.Error("expected full restart")
					}
					io.WriteString(w, samplePayload)
					return
				}
				if got := r.Header.Get("Range"); got != "bytes=4-" {
					t.Errorf("range %q", got)
				}
				switch mode {
				case "ignored":
					io.WriteString(w, samplePayload)
				case "rejected":
					w.WriteHeader(416)
				default:
					w.Header().Set("Content-Range", "bytes 4-9/10")
					w.WriteHeader(206)
					io.WriteString(w, "efghij")
				}
			})
			dir := t.TempDir()
			var logs []string
			d.logf = func(msg string) { logs = append(logs, msg) }
			if mode == "later-run" {
				if _, err := d.fetch(t.Context(), dir, url, "release", sampleDigest); err == nil || calls.Load() != 6 {
					t.Fatalf("expected exhausted retries: %v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, "release")); !os.IsNotExist(err) {
					t.Fatal("partial visible to offline installer")
				}
			}
			path, err := d.fetch(t.Context(), dir, url, "release", sampleDigest)
			if err != nil {
				t.Fatalf("%v: %v", err, logs)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != samplePayload {
				t.Fatalf("unexpected result %q: %v", got, err)
			}
			if !strings.Contains(strings.Join(logs, " "), "100%") {
				t.Fatal("missing progress")
			}
		})
	}
}

func TestDownloadRejectsInvalidResponse(t *testing.T) {
	for _, mode := range []string{"range", "wrong-digest", "oversize", "missing", "unknown-size"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			d, url := testDownloader(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch mode {
				case "range":
					w.Header().Set("Content-Range", "bytes 1-10/11")
					w.WriteHeader(206)
				case "wrong-digest":
					io.WriteString(w, "corruption")
					return
				case "oversize":
					w.Header().Set("Content-Length", "101")
				case "unknown-size":
					w.(http.Flusher).Flush()
					io.WriteString(w, strings.Repeat("x", 101))
					return
				case "missing":
					w.WriteHeader(404)
					return
				}
				io.WriteString(w, samplePayload)
			})
			dir := t.TempDir()
			if _, err := d.fetch(t.Context(), dir, url, "release", sampleDigest); err == nil || calls.Load() != 1 {
				t.Fatalf("unexpected download result %v", err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("invalid download retained")
			}
		})
	}
}

func TestDownloadStalledBody(t *testing.T) {
	const length = 128 << 10
	data := strings.Repeat("a", length)
	var calls atomic.Int32
	d, url := testDownloader(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", fmt.Sprint(length))
			io.WriteString(w, data[:length/2])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		var start int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &start); err != nil || start <= 0 || start > length/2 {
			t.Errorf("bad resume position %d", start)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, length-1, length))
		w.WriteHeader(206)
		io.WriteString(w, data[start:])
	})
	d.limit = length
	d.idle = 500 * time.Millisecond
	if _, err := d.fetch(t.Context(), t.TempDir(), url, "release", fmt.Sprintf("%x", sha256.Sum256([]byte(data)))); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadDeadline(t *testing.T) {
	d, url := testDownloader(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	_, err := d.fetch(ctx, t.TempDir(), url, "release", sampleDigest)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestSlowDownloadWithProgress(t *testing.T) {
	d, url := testDownloader(t, func(w http.ResponseWriter, r *http.Request) {
		for _, c := range samplePayload {
			fmt.Fprintf(w, "%c", c)
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
	})
	d.idle = 300 * time.Millisecond
	if _, err := d.fetch(t.Context(), t.TempDir(), url, "release", sampleDigest); err != nil {
		t.Fatal(err)
	}
}
