//go:build !go1.28 || (!arm64 && !amd64)

package wire

import "unicode/utf8"

func validUTF8Long(b []byte) bool {
	return validUTF8LongSWAR(b)
}

func validUTF8NonASCII(b []byte) bool {
	return utf8.Valid(b)
}
