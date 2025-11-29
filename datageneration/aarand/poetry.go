package aarand

import (
	"fmt"
	"unsafe"
)

const (
	poolSize       = 32 * 1024
	int64PhraseLen = 16
	bytePhraseLen  = int64PhraseLen * 8
	// Don't change the length of this string, it comes out to 256 phrases below
	poems = `
The Jabberwocky, Lewis Carroll

'Twas brillig, and the slithy toves
 Did gyre and gimble in the wabe:
All mimsy were the borogoves,
 And the mome raths outgrabe.

"Beware the Jabberwock, my son!
 The jaws that bite, the claws that catch!
Beware the Jubjub bird, and shun
 The frumious Bandersnatch!"

He took his vorpal sword in hand;
 Long time the manxome foe he sought-
So rested he by the Tumtum tree
 And stood awhile in thought.

And, as in uffish thought he stood,
 The Jabberwock, with eyes of flame,
Came whiffling through the tulgey wood,
 And burbled as it came!

One, two! One, two! And through and through
 The vorpal blade went snicker-snack!
He left it dead, and with its head
 He went galumphing back.

"And hast thou slain the Jabberwock?
 Come to my arms, my beamish boy!
O frabjous day! Callooh! Callay!"
 He chortled in his joy.

'Twas brillig, and the slithy toves
 Did gyre and gimble in the wabe:
All mimsy were the borogoves,
 And the mome raths outgrabe.


Daffodils, William Wordsworth

I wandered lonely as a cloud
That floats on high o'er vales and hills,
When all at once I saw a crowd,
A host, of golden daffodils;
Beside the lake, beneath the trees,
Fluttering and dancing in the breeze.

Continuous as the stars that shine
And twinkle on the milky way,
They stretched in never-ending line
Along the margin of a bay:
Ten thousand saw I at a glance,
Tossing their heads in sprightly dance.

The waves beside them danced; but they
Out-did the sparkling waves in glee:
A poet could not but be gay,
In such a jocund company:
I gazed—and gazed—but little thought
What wealth the show to me had brought:

For oft, when on my couch I lie
In vacant or in pensive mood,
They flash upon that inward eye
Which is the bliss of solitude;
And then my heart with pleasure fills,
And dances with the daffodils.


Two Giant Fat People, Hafiz

God and I have become
Like two giant fat people
Living in a tiny boat.

We keep
Bumping into each other
And laughing.


Furuike, Matsuo Basho

Furuike ya
kawazu tobikomu
mizu no oto
`
)

type phraseBytes [bytePhraseLen]byte
type phraseInt64 [int64PhraseLen]uint64

type PoetryReader struct {
	rand      *aaRand
	pool      []byte
	poolIndex int
	phrases   []phraseInt64
}

// NewPoetryReader creates a new PoetryReader with the given seed
// PoetryReader generates repeatable data only if the buffer size is always a multiple of 128 bytes (except the final read if the object size is not a multiple of 128 bytes).
func NewPoetryReader(seed int64) *PoetryReader {
	// break poem into 128 byte phrases
	phrases := make([]phraseInt64, 0)
	for i := 0; i < len(poems); i += 8 {
		var phrase phraseBytes
		for j := 0; j < bytePhraseLen; j++ {
			phrase[j] = poems[(i+j)%len(poems)]
		}
		phrases = append(phrases, *(*phraseInt64)(unsafe.Pointer(&phrase)))
	}

	pr := &PoetryReader{
		rand:      New(seed),
		pool:      make([]byte, poolSize),
		poolIndex: 0,
		phrases:   phrases,
	}
	err := pr.fillPool()
	if err != nil {
		// This can never happen
		panic(fmt.Sprintf("Error filling pool: %v", err))
	}
	return pr
}

func (pr *PoetryReader) fillPool() error {
	_, err := pr.rand.Read(pr.pool)
	pr.poolIndex = 0
	return err
}

// Read reads random phrases of poetry from the Poetry reader
func (pr *PoetryReader) Read(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}

	numPhrases := n / bytePhraseLen

	pStart := (*[1]phraseInt64)(unsafe.Pointer(&p[0]))
	pPhrases := unsafe.Slice(&pStart[0], numPhrases)

	for i := 0; i < numPhrases; i++ {
		pPhrases[i] = pr.phrases[pr.pool[pr.poolIndex]]
		pr.poolIndex++
		if pr.poolIndex == poolSize {
			err := pr.fillPool()
			if err != nil {
				// This can never happen
				panic(fmt.Sprintf("Error filling pool: %v", err))
			}
		}
	}

	return n, nil
}
