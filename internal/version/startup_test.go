package version

import (
	"fmt"
	"os"
	"strings"
	"testing"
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
