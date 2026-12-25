package wire

import "encoding/binary"

func isASCIILongSWAR(b []byte) bool {
	n := len(b)
	i := 0
	for i+32 <= n {
		w0 := binary.LittleEndian.Uint64(b[i:])
		w1 := binary.LittleEndian.Uint64(b[i+8:])
		w2 := binary.LittleEndian.Uint64(b[i+16:])
		w3 := binary.LittleEndian.Uint64(b[i+24:])
		if (w0|w1|w2|w3)&0x8080808080808080 != 0 {
			return false
		}
		i += 32
	}
	for i+8 <= n {
		if binary.LittleEndian.Uint64(b[i:])&0x8080808080808080 != 0 {
			return false
		}
		i += 8
	}
	if i < n && n >= 8 {
		return binary.LittleEndian.Uint64(b[n-8:])&0x8080808080808080 == 0
	}
	for ; i < n; i++ {
		if b[i] >= 0x80 {
			return false
		}
	}
	return true
}

func validBoolBytesSWAR(b []byte) bool {
	n := len(b)
	i := 0
	for i+32 <= n {
		w0 := binary.LittleEndian.Uint64(b[i:])
		w1 := binary.LittleEndian.Uint64(b[i+8:])
		w2 := binary.LittleEndian.Uint64(b[i+16:])
		w3 := binary.LittleEndian.Uint64(b[i+24:])
		if (w0|w1|w2|w3)&0xFEFEFEFEFEFEFEFE != 0 {
			return false
		}
		i += 32
	}
	for i+8 <= n {
		if binary.LittleEndian.Uint64(b[i:])&0xFEFEFEFEFEFEFEFE != 0 {
			return false
		}
		i += 8
	}
	if i < n && n >= 8 {
		return binary.LittleEndian.Uint64(b[n-8:])&0xFEFEFEFEFEFEFEFE == 0
	}
	for ; i < n; i++ {
		if b[i] > 1 {
			return false
		}
	}
	return true
}

func validate1BVarintsPrefixSWAR(b []byte, count int) int {
	limit := min(len(b), count)
	i := 0
	for i+8 <= limit {
		w := binary.LittleEndian.Uint64(b[i:])
		if w&0x0101010101010101 != 0x0101010101010101 {
			break
		}
		i += 8
	}
	return i
}

func decode1BVarintsUint32SWAR(src []byte, dst []uint32) int {
	limit := min(len(src), len(dst))
	i := 0
	for i+8 <= limit {
		w := binary.LittleEndian.Uint64(src[i:])
		if w&0x0101010101010101 != 0x0101010101010101 {
			break
		}
		d := dst[i : i+8 : i+8]
		d[0] = uint32((w >> 1) & 0x7F)
		d[1] = uint32((w >> 9) & 0x7F)
		d[2] = uint32((w >> 17) & 0x7F)
		d[3] = uint32((w >> 25) & 0x7F)
		d[4] = uint32((w >> 33) & 0x7F)
		d[5] = uint32((w >> 41) & 0x7F)
		d[6] = uint32((w >> 49) & 0x7F)
		d[7] = uint32((w >> 57) & 0x7F)
		i += 8
	}
	return i
}

func decode1BVarintsInt32SWAR(src []byte, dst []int32) int {
	limit := min(len(src), len(dst))
	i := 0
	for i+8 <= limit {
		w := binary.LittleEndian.Uint64(src[i:])
		if w&0x0101010101010101 != 0x0101010101010101 {
			break
		}
		d := dst[i : i+8 : i+8]
		u0 := uint32((w >> 1) & 0x7F)
		u1 := uint32((w >> 9) & 0x7F)
		u2 := uint32((w >> 17) & 0x7F)
		u3 := uint32((w >> 25) & 0x7F)
		u4 := uint32((w >> 33) & 0x7F)
		u5 := uint32((w >> 41) & 0x7F)
		u6 := uint32((w >> 49) & 0x7F)
		u7 := uint32((w >> 57) & 0x7F)
		d[0] = int32(u0>>1) ^ -int32(u0&1)
		d[1] = int32(u1>>1) ^ -int32(u1&1)
		d[2] = int32(u2>>1) ^ -int32(u2&1)
		d[3] = int32(u3>>1) ^ -int32(u3&1)
		d[4] = int32(u4>>1) ^ -int32(u4&1)
		d[5] = int32(u5>>1) ^ -int32(u5&1)
		d[6] = int32(u6>>1) ^ -int32(u6&1)
		d[7] = int32(u7>>1) ^ -int32(u7&1)
		i += 8
	}
	return i
}
