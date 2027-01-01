package version

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Each iteration starts with a newly published file, including the cost
// of the first decode. No HTTP traffic or live config files are used.
func BenchmarkWarmCards(b *testing.B) {
	b.Cleanup(SetConfigDirForTesting(b.TempDir()))
	cache := Cache{}
	for i := range 64 {
		key := fmt.Sprintf("owner/kk-start-%03d", i)
		cache[key] = CacheEntry{Latest: "v2", RepoStatus: "active", CheckedAt: time.Now(), Readme: strings.Repeat("x", 8192)}
	}
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		SaveCache(cache)
		b.StartTimer()
		for key := range cache {
			if got := GetRepoData(key); got.Latest != "v2" {
				b.Fatal(got)
			}
		}
	}
}

func TestWarmCardsPrivateAndReplaced(t *testing.T) {
	path := isolatedCachePath(t)
	const repo = "owner/tool"
	stamp := time.Now().Truncate(time.Second)
	publish := func(tag string) {
		SaveCache(Cache{repo: {Latest: tag, RepoStatus: "active", CheckedAt: stamp, Languages: map[string]int{"Go": 7}}})
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	publish("v1")
	card := GetRepoData(repo)
	card.Languages["Go"] = 0
	copy := LoadCache()
	copy[repo].Languages["Go"] = 1
	delete(copy, repo)
	if got := GetRepoData(repo); got.Latest != "v1" || got.Languages["Go"] != 7 {
		t.Fatalf("shared state escaped: %+v", got)
	}
	publish("v2")
	if got := GetRepoData(repo); got.Latest != "v2" {
		t.Fatalf("stale after replacement: %+v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if len(LoadCache()) != 0 {
		t.Fatal("deleted snapshot still visible")
	}
}

type startupTransport func(*http.Request) (*http.Response, error)

func (f startupTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestStartupReleaseRequestShared(t *testing.T) {
	t.Cleanup(SetConfigDirForTesting(t.TempDir()))
	t.Setenv("GITHUB_TOKEN", "")
	resetTokenState(t, t.TempDir())
	old := ghClient
	defer func() { ghClient = old }()
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		var releases atomic.Int32
		ghClient = &http.Client{Transport: startupTransport(func(req *http.Request) (*http.Response, error) {
			data := "{}"
			if strings.HasSuffix(req.URL.Path, "/releases/latest") {
				releases.Add(1)
				<-gate
				data = `{"tag_name":"v2","body":"notes"}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(data)), Request: req}, nil
		})}
		const repo = "owner/tool"
		var card RepoData
		var notes ReleaseInfo
		var err error
		go func() { card = GetRepoData(repo) }()
		go func() { notes, err = GetChangelog(repo) }()
		synctest.Wait()
		if got := releases.Load(); got != 1 {
			t.Errorf("overlapping card and notes made %d release requests, want 1", got)
		}
		// A newly accepted credential must not join an anonymous request.
		t.Setenv("GITHUB_TOKEN", "test-only")
		go func() { _, _ = fetchRelease(repo) }()
		synctest.Wait()
		if got := releases.Load(); got != 2 {
			t.Errorf("credential change did not start a separate request: %d", got)
		}
		close(gate)
		synctest.Wait()
		if card.Latest != "v2" || card.Body != "notes" || notes.Body != "notes" || err != nil {
			t.Fatalf("card=%+v notes=%+v err=%v", card, notes, err)
		}
		if _, err := RefreshChangelog(repo); err != nil || releases.Load() != 3 {
			t.Fatalf("manual refresh did not issue a fresh request: %v, %d", err, releases.Load())
		}
	})
}
