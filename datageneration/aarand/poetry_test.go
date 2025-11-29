package aarand

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

func TestPoetryReaderDataIsCompressibleWithGzip(t *testing.T) {
	seed := int64(1919)
	size := int64(1024 * 1024)
	maxCompressedSize := int(float64(size) * 0.8)

	pr := NewPoetryReader(seed)

	data := make([]byte, size)
	if _, err := io.ReadFull(pr, data); err != nil {
		t.Fatalf("Failed to read data from poetry reader, err=%+v", err)
	}
	var compressed bytes.Buffer
	gzipWriter := gzip.NewWriter(&compressed)
	if _, err := gzipWriter.Write(data); err != nil {
		t.Fatalf("Failed to gzip data, err=%+v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("Failed to close gzip writer, err=%+v", err)
	}
	if compressed.Len() > maxCompressedSize {
		t.Fatalf("Compressed data is not compressed enough, size=%d, compressedLength=%d", size, compressed.Len())
	}
	gzipReader, err := gzip.NewReader(&compressed)
	if err != nil {
		t.Fatalf("Failed to create gzip reader, err=%+v", err)
	}
	decompressed := make([]byte, size)
	if _, err := io.ReadFull(gzipReader, decompressed); err != nil {
		t.Fatalf("Failed to read decompressed data, err=%+v", err)
	}
	if !bytes.Equal(data, decompressed) {
		t.Fatalf("Decompressed data does not match original data")
	}
}
