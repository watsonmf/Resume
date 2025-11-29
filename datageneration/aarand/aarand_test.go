package aarand

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"testing"
)

func TestAARandIsRepeatable(t *testing.T) {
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
			rand1 := New(tc.seed)
			rand2 := New(tc.seed)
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
