# High-Speed Random Data Generator
The aarand package, named after a Key and Peele skit about a substitute teacher ("You done messed up A-A-ron" -- it was late and I couldn't think of a better name) provides very high-speed random data generation for use in benchmarking and data movement scenarios. It is much faster than the typical rand package.

Go's unsafe package is used here to xor data at x86 word size (typically 8 bytes) which provides a significant speedup over standard bitwise operations. This does mean that the generated data is not cryptographically secure, but it is sufficient for most benchmarking and data movement use cases.
