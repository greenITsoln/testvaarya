package files_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"varyaa/api/internal/files"
)

func TestDiskSurvivesStoreReopen(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	key := strings.Repeat("a", 64)
	body := []byte("persist-me")
	ctx := context.Background()

	first, err := files.NewDisk(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Put(ctx, key, body); err != nil {
		t.Fatal(err)
	}

	second, err := files.NewDisk(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := second.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(body) {
		t.Fatalf("body %q", got)
	}
	info, err := os.Stat(filepath.Join(root, key))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
}