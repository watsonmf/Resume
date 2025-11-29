package aarand

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
)

func TestCompressibleIsRepeatable(t *testing.T) {
	tt := []struct {
		seed      int64
		toCopyKiB int64
	}{{
		seed:      1,
		toCopyKiB: 256,
	}, {
		seed:      19,
		toCopyKiB: 1024,
	}, {
		seed:      2000,
		toCopyKiB: 1,
	}}
	for _, tc := range tt {
		t.Run(fmt.Sprintf("Copy%dKiBWithSeed%d", tc.toCopyKiB, tc.seed), func(st *testing.T) {
			rand1 := NewCompressible(tc.seed)
			rand2 := NewCompressible(tc.seed)
			hash1 := sha256.New()
			hash2 := sha256.New()

			if _, err := io.CopyN(hash1, rand1, tc.toCopyKiB*1024); err != nil {
				st.Fatalf("Failed to copy into hash1, err=%+v", err)
			}
			if _, err := io.CopyN(hash2, rand2, tc.toCopyKiB*1024); err != nil {
				st.Fatalf("Failed to copy into hash2, err=%+v", err)
			}

			hash1Sum := hash1.Sum(nil)
			hash2Sum := hash2.Sum(nil)
			if !bytes.Equal(hash1Sum, hash2Sum) {
				st.Fatalf("Different hashes generated from seed %d\nhash1=%+v\nhash2=%+v", tc.seed, hash1Sum, hash2Sum)
			}
		})
	}
}

func TestCompressibleDataIsCompressibleWithGzip(t *testing.T) {
	seed := int64(1919)
	size := int64(1024 * 1024)
	maxCompressedSize := int(float64(size) * 0.8)

	rand := NewCompressible(seed)

	data := make([]byte, size)
	if _, err := io.ReadFull(rand, data); err != nil {
		t.Fatalf("Failed to read data from rand, err=%+v", err)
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

func TestCompressibleWithMultipleSizeBuffers(t *testing.T) {
	t.Skip("This test fails because the underlying compressible random generator write too many zeros at the end of each Read cycle. This is scheduled to be fixed in VAIL-6600")
	seed := int64(139)
	size1 := int64(33)
	size2 := int64(19199)
	size3 := int64(42001)
	size4 := int64(333)
	sizeTotal := size1 + size2 + size3 + size4

	rand1 := NewCompressible(seed)
	rand2 := NewCompressible(seed)

	hash1 := sha256.New()
	hash2 := sha256.New()

	if _, err := io.CopyN(hash1, rand1, size1); err != nil {
		t.Fatalf("Failed to copy first set into hash1, err=%+v", err)
	}
	if _, err := io.CopyN(hash1, rand1, size2); err != nil {
		t.Fatalf("Failed to copy second set into hash1, err=%+v", err)
	}
	if _, err := io.CopyN(hash1, rand1, size3); err != nil {
		t.Fatalf("Failed to copy third set into hash1, err=%+v", err)
	}
	if _, err := io.CopyN(hash1, rand1, size4); err != nil {
		t.Fatalf("Failed to copy fourth set into hash1, err=%+v", err)
	}
	if _, err := io.CopyN(hash2, rand2, sizeTotal); err != nil {
		t.Fatalf("Failed to copy into hash2, err=%+v", err)
	}

	hash1Sum := hash1.Sum(nil)
	hash2Sum := hash2.Sum(nil)
	if !bytes.Equal(hash1Sum, hash2Sum) {
		t.Fatalf("Different hashes generated from seed %d\nhash1=%+v\nhash2=%+v", seed, hash1Sum, hash2Sum)
	}
}
