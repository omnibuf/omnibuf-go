//go:build !go1.28 || (!arm64 && !amd64)

package wire

import "encoding/binary"

//go:noinline
func isASCIILong(b []byte) bool {
	return isASCIILongSWAR(b)
}

func validBoolBytes(b []byte) bool {
	return validBoolBytesSWAR(b)
}

func validate1BVarintsPrefix(b []byte, count int) int {
	return validate1BVarintsPrefixSWAR(b, count)
}

func decode1BVarintsUint32(src []byte, dst []uint32) int {
	return decode1BVarintsUint32SWAR(src, dst)
}

func decode1BVarintsInt32(src []byte, dst []int32) int {
	return decode1BVarintsInt32SWAR(src, dst)
}

// Keep unused-import guard clean; SWAR helpers live in simd_swar.go.
var _ = binary.LittleEndian
