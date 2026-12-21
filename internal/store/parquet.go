package store

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/parquet-go/parquet-go"
)

// WriteParquet writes a typed slice to a Zstd-compressed Parquet file atomically (zero-CGO).
func WriteParquet[T any](path string, rows []T) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	writer := parquet.NewGenericWriter[T](f, parquet.Compression(&parquet.Zstd))
	if _, err := writer.Write(rows); err != nil {
		_ = writer.Close()
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("parquet write %s: %w", path, err)
	}
	if err := writer.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return fmt.Errorf("parquet close %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// ReadParquet reads all typed rows from a Parquet archive file.
func ReadParquet[T any](path string) ([]T, error) {
	return parquet.ReadFile[T](path)
}
