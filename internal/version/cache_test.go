package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func isolatedCachePath(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(SetConfigDirForTesting(dir))
	return filepath.Join(dir, "cache.json")
}

// Hold the file open across a write to reproduce a reader paused between
// Open and Read. Either reader must see one complete snapshot.
func TestCacheSnapshotSurvivesReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("open file replacement has different sharing semantics on Windows")
	}
	path := isolatedCachePath(t)
	SaveCache(Cache{"a/b": {Latest: "v1"}})
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	SaveCache(Cache{"a/b": {Latest: "v2"}})
	var before Cache
	if err := json.NewDecoder(reader).Decode(&before); err != nil {
		t.Fatal(err)
	}
	if before["a/b"].Latest != "v1" || LoadCache()["a/b"].Latest != "v2" {
		t.Fatalf("old reader: %+v, new reader: %+v", before, LoadCache())
	}
}

func TestCacheReplacementFailureCleansUp(t *testing.T) {
	path := isolatedCachePath(t)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	SaveCache(Cache{"a/b": {Latest: "v2"}})
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 || !entries[0].IsDir() || entries[0].Name() != "cache.json" {
		t.Fatalf("unexpected files: %v, %v", entries, err)
	}
}

func TestCacheNullRecoversOnNextWrite(t *testing.T) {
	path := isolatedCachePath(t)
	if err := os.WriteFile(path, []byte("null"), 0600); err != nil {
		t.Fatal(err)
	}
	if LoadCache() == nil {
		t.Fatal("a null cache cannot accept a new repository")
	}
	updateCacheEntry("a/b", func(e CacheEntry) CacheEntry { e.Latest = "v1"; return e })
	if got := LoadCache()["a/b"].Latest; got != "v1" {
		t.Fatal(got)
	}
}
