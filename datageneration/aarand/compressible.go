package aarand

import (
	"unsafe"
)

const (
	int64Randoms     = 192
	int64Zeros       = 64
	int64PatternSize = int64Randoms + int64Zeros
	byteRandoms      = int64Randoms * 8
	byteZeros        = int64Zeros * 8
	bytePatternSize  = int64PatternSize * 8
)

type compressible struct {
	reader *aaRand
	i      int64 //int64 written
	int64R int   //int64 remainder
	byteR  int   // byte remainder
}

// NewCompressible returns a new compressible reader with a seed for the underlying aaRand reader.
func NewCompressible(seed int64) *compressible {
	return &compressible{
		reader: &aaRand{seed: seed},
	}
}

// Read copies data from the underlying aaRand reader while interspersing zeros for compressibility. Read is compatible with any length of byte slice.
func (c *compressible) Read(p []byte) (int, error) {
	pIndex := 0
	n := len(p)
	if n == 0 {
		return 0, nil
	}

	if c.byteR > 0 {
		if c.i%bytePatternSize < byteRandoms {
			b, err := c.reader.Read(p[0:c.byteR])
			if err != nil {
				return b, err
			}
			pIndex += b
		} else {
			for ; pIndex < c.byteR; pIndex++ {
				p[pIndex] = 0
			}
		}
		c.byteR = 0
	}

	pStart := (*[1]uint64)(unsafe.Pointer(&p[pIndex]))
	pInt64 := unsafe.Slice(&pStart[0], n/8)

	if c.int64R > 0 {
		remainder := c.int64R
		if remainder > (n-pIndex)/8 {
			remainder = (n - pIndex) / 8
		}
		toRead := remainder
		if remainder > int64Zeros {
			toRead = remainder - int64Zeros
		}
		j := 0
		if toRead > 0 {
			readBytes, err := c.reader.Read(p[pIndex : pIndex+toRead*8])
			if err != nil {
				return 0, err
			}
			pIndex += readBytes
			remainder -= toRead
			toZero := remainder
			j = toRead
			for ; j < toRead+toZero; j++ {
				pInt64[j] = 0
				pIndex += 8
			}
		}
		pStart = (*[1]uint64)(unsafe.Pointer(&p[pIndex]))
		pInt64 = unsafe.Slice(&pStart[0], (n-pIndex)/8)
	}
	int64Size := (n - pIndex) / 8
	numPatterns := int64Size / int64PatternSize

	for i := 0; i < numPatterns; i++ {
		readBytes, err := c.reader.Read(p[pIndex : pIndex+byteRandoms])
		pIndex += readBytes
		if err != nil {
			return 0, err
		}
		for j := (i * int64PatternSize) + int64Randoms; j < (i+1)*int64PatternSize; j++ {
			pInt64[j] = 0
			pIndex += 8
		}
	}

	patternRemainder := bytePatternSize - int((c.i+int64(pIndex))%bytePatternSize)
	if c.i == 0 {
		patternRemainder = bytePatternSize
	}
	if patternRemainder+pIndex > n {
		c.int64R = (patternRemainder + pIndex - n) / 8
		c.byteR = (patternRemainder + pIndex - n) % 8
		patternRemainder = n - pIndex
	}

	remainderInt64 := patternRemainder / 8
	remainderBytes := patternRemainder % 8

	if remainderInt64 > 0 {
		toRead := min(remainderInt64, int64Randoms)
		readBytes, err := c.reader.Read(p[numPatterns*bytePatternSize : (numPatterns*bytePatternSize)+toRead*8])
		if err != nil {
			return 0, err
		}
		pIndex += readBytes
		if remainderInt64 > int64Randoms {
			toZero := remainderInt64 - int64Randoms
			for i := 0; i < toZero; i++ {
				pInt64[numPatterns*int64PatternSize+int64Randoms+i] = 0
				pIndex += 8
			}
		}
	}

	if remainderBytes > 0 {
		c.byteR = 8 - remainderBytes
		if (c.i+int64(pIndex))%bytePatternSize < byteRandoms {
			b, err := c.reader.Read(p[pIndex : pIndex+remainderBytes])
			if err != nil {
				return 0, err
			}
			pIndex += b
		} else {
			for i := 0; i < remainderBytes; i++ {
				p[pIndex+i] = 0
				pIndex++
			}
		}
	}

	c.i += int64(pIndex)
	return pIndex, nil
}
