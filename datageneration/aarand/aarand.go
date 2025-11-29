package aarand

import (
	"math/rand"
	"unsafe"
)

const (
	pool1Size        = 96 * 1024
	pool2Size        = 64 * 1024
	CombinedPoolSize = pool1Size + pool2Size
	int64Size        = 8
)

type pool struct {
	i    int
	data []byte
}

// aaRand is a high-speed random generator that uses two pools of random data, read consecutively from rand.Rand, to generate very high-speed pseudo-random data.
// The algorithm xors each 64 bit block of p1 with the first 64 bit block of p2. When p1 is traversed, the index to p2 in incremented by one and the operation repeats. When both pools have been completely used (for a total of pool1Size * pool2Size bytes), two new pools are read from rand.Rand with the seed incremented by one.
// offset is to track the int64 word alignment for p2 in the case that the size of the read buffer p is not divisible by 8.
type aaRand struct {
	seed   int64
	p1     pool
	p2     pool
	offset int
}

func New(seed int64) *aaRand {
	return &aaRand{seed: seed}
}

// Read will generate random data to fill p and will always return len(p) and a nil error.
// The first call to Read will build the pools used for the random generation.
func (r *aaRand) Read(p []byte) (int, error) {
	if len(r.p1.data) == 0 {
		r.p1.data, r.p2.data = generatePools(r.seed)
	}

	var n int
	for n < len(p) {
		xor := byteToUint64(r.p2.data[r.p2.i:r.p2.i+int64Size], r.offset)
		bytesToCopy := min(len(r.p1.data)-r.p1.i, len(p)-n)
		int64ToCopy := bytesToCopy / int64Size
		if int64ToCopy > 0 {
			xor64n(p, r.p1.data, n, r.p1.i, int64ToCopy, xor)
			n += int64ToCopy * int64Size
			r.p1.i += int64ToCopy * int64Size
		}
		bytesToCopy = bytesToCopy % int64Size
		var i int
		for i = 0; i < bytesToCopy; i++ {
			p[n+i] = r.p1.data[r.p1.i+i] ^ r.p2.data[r.p2.i+(r.offset+i)%int64Size]
		}
		r.offset = (r.offset + bytesToCopy) % int64Size
		n += i
		r.p1.i += i

		hitEndOfPool1 := (len(r.p1.data)-r.p1.i == 0)

		if hitEndOfPool1 {
			r.p1.i = 0
			r.p2.i++
			if len(r.p2.data)-r.p2.i < int64Size {
				r.seed += 1
				r.p1.data, r.p2.data = generatePools(r.seed)
				r.p2.i = 0
			}
		}
	}

	return n, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func generatePools(seed int64) ([]byte, []byte) {
	pool1 := make([]byte, pool1Size)
	pool2 := make([]byte, pool2Size)

	r := rand.New(rand.NewSource(seed))
	_, err := r.Read(pool1)
	if err != nil {
		panic(err)
	}
	_, err = r.Read(pool2)
	if err != nil {
		panic(err)
	}
	return pool1, pool2
}

func byteToUint64(b []byte, offset int) uint64 {
	return uint64(b[offset]) |
		uint64(b[(offset+1)%8])<<8 |
		uint64(b[(offset+2)%8])<<16 |
		uint64(b[(offset+3)%8])<<24 |
		uint64(b[(offset+4)%8])<<32 |
		uint64(b[(offset+5)%8])<<40 |
		uint64(b[(offset+6)%8])<<48 |
		uint64(b[(offset+7)%8])<<56
}

// xor64n uses golang's unsafe package to operate directly on the memory range of the given source bytes as an array of int64s. Calculation of remaining array size is performed at the start of each call to the Read method in order to avoid boundary checking in the unsafe xor loop.
func xor64n(dst, src []byte, dstIndex, srcIndex, n int, xor uint64) {
	sStart := (*[1]uint64)(unsafe.Pointer(&src[srcIndex]))
	s := unsafe.Slice(&sStart[0], n)
	dStart := (*[1]uint64)(unsafe.Pointer(&dst[dstIndex]))
	d := unsafe.Slice(&dStart[0], n)

	for i := 0; i < n; i++ {
		d[i] = s[i] ^ xor
	}
}
