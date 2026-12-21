package store

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestUploadParquetDirSigV4AndDeleteLocal(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "market_ohlc.parquet")
	f2 := filepath.Join(dir, "ignore.txt")
	if err := os.WriteFile(f1, []byte("PAR1-dummy-zstd-payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("not parquet"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var gotPaths []string
	var gotAuth, gotHash, gotDate string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		mu.Lock()
		gotPaths = append(gotPaths, r.URL.Path)
		gotAuth = r.Header.Get("Authorization")
		gotHash = r.Header.Get("x-amz-content-sha256")
		gotDate = r.Header.Get("x-amz-date")
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := S3ArchiveConfig{
		Endpoint:    srv.URL,
		Bucket:      "gemora-cold",
		Region:      "garage",
		AccessKey:   "GKtestaccess",
		SecretKey:   "secret-test-key-0123456789",
		Prefix:      "world-1",
		DeleteLocal: true,
	}
	keys, err := UploadParquetDir(context.Background(), cfg, dir)
	if err != nil {
		t.Fatalf("UploadParquetDir failed: %v", err)
	}
	if len(keys) != 1 || keys[0] != "world-1/market_ohlc.parquet" {
		t.Fatalf("unexpected uploaded keys: %+v", keys)
	}
	if len(gotPaths) != 1 || gotPaths[0] != "/gemora-cold/world-1/market_ohlc.parquet" {
		t.Fatalf("unexpected path-style URL: %+v", gotPaths)
	}
	if !strings.HasPrefix(gotAuth, "AWS4-HMAC-SHA256 Credential=GKtestaccess/") || !strings.Contains(gotAuth, "/garage/s3/aws4_request") {
		t.Fatalf("invalid SigV4 Authorization header: %s", gotAuth)
	}
	if len(gotHash) != 64 || len(gotDate) != 16 {
		t.Fatalf("invalid amz headers: hash=%q date=%q", gotHash, gotDate)
	}
	if _, err := os.Stat(f1); !os.IsNotExist(err) {
		t.Fatalf("expected DeleteLocal to remove %s", f1)
	}
	if _, err := os.Stat(f2); err != nil {
		t.Fatalf("non-parquet file should remain untouched: %v", err)
	}
}
