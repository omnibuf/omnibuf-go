//go:build go1.28 && arm64

package wire

import (
	"encoding/binary"
	"simd/archsimd"
	"unicode/utf8"
)

// Keiser-Lemire UTF-8 lookup tables (16-byte NEON VTBL).
var (
	utf8B1Hi16 = [16]uint8{
		0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02,
		0x80, 0x80, 0x80, 0x80,
		0x21, 0x01, 0x15, 0x49,
	}
	utf8B1Lo16 = [16]uint8{
		0xE7, 0xA3, 0x83, 0x83, 0x8B, 0xCB, 0xCB, 0xCB,
		0xCB, 0xCB, 0xCB, 0xCB, 0xCB, 0xDB, 0xCB, 0xCB,
	}
	utf8B2Hi16 = [16]uint8{
		0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
		0xE6, 0xAE, 0xBA, 0xBA,
		0x01, 0x01, 0x01, 0x01,
	}
	utf8Incomplete16 = [16]uint8{
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xEF, 0xDF, 0xBF,
	}
)

func isASCIIVec16(v archsimd.Uint8x16) bool {
	u := v.ReshapeToUint64s()
	return (u.Elem(0)|u.Elem(1))&0x8080808080808080 == 0
}

func isZeroVec16(v archsimd.Uint8x16) bool {
	u := v.ReshapeToUint64s()
	return (u.Elem(0) | u.Elem(1)) == 0
}

func validUTF8Long(b []byte) bool {
	i := 0
	for len(b)-i >= 256 {
		s := b[i : i+256 : i+256]
		a0 := archsimd.LoadUint8x16Array((*[16]byte)(s[0:16])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[16:32]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[32:48]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[48:64])))
		a1 := archsimd.LoadUint8x16Array((*[16]byte)(s[64:80])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[80:96]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[96:112]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[112:128])))
		a2 := archsimd.LoadUint8x16Array((*[16]byte)(s[128:144])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[144:160]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[160:176]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[176:192])))
		a3 := archsimd.LoadUint8x16Array((*[16]byte)(s[192:208])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[208:224]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[224:240]))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[240:256])))
		if !isASCIIVec16(a0.Or(a1).Or(a2.Or(a3))) {
			return validUTF8SIMD16(b[i:])
		}
		i += 256
	}
	rem := b[i:]
	if len(rem) >= 16 {
		var acc archsimd.Uint8x16
		j := 0
		for ; j+64 <= len(rem); j += 64 {
			s := rem[j : j+64 : j+64]
			acc = acc.Or(archsimd.LoadUint8x16Array((*[16]byte)(s[0:16])).
				Or(archsimd.LoadUint8x16Array((*[16]byte)(s[16:32])))).
				Or(archsimd.LoadUint8x16Array((*[16]byte)(s[32:48])).
					Or(archsimd.LoadUint8x16Array((*[16]byte)(s[48:64]))))
		}
		for ; j+16 <= len(rem); j += 16 {
			acc = acc.Or(archsimd.LoadUint8x16(rem[j:]))
		}
		acc = acc.Or(archsimd.LoadUint8x16(rem[len(rem)-16:]))
		if isASCIIVec16(acc) {
			return true
		}
		return validUTF8SIMD16(rem)
	}
	if len(rem) >= 8 {
		if (binary.LittleEndian.Uint64(rem)|binary.LittleEndian.Uint64(rem[len(rem)-8:]))&0x8080808080808080 == 0 {
			return true
		}
	}
	return utf8.Valid(rem)
}

func validUTF8NonASCII(b []byte) bool {
	return validUTF8SIMD16(b)
}

func validUTF8SIMD16(b []byte) bool {
	lutB1Hi := archsimd.LoadUint8x16Array(&utf8B1Hi16)
	lutB1Lo := archsimd.LoadUint8x16Array(&utf8B1Lo16)
	lutB2Hi := archsimd.LoadUint8x16Array(&utf8B2Hi16)
	vIncomplete := archsimd.LoadUint8x16Array(&utf8Incomplete16)
	v0F := archsimd.BroadcastUint8x16(0x0F)
	v80 := archsimd.BroadcastUint8x16(0x80)
	vE0 := archsimd.BroadcastUint8x16(0xE0)
	vF0 := archsimd.BroadcastUint8x16(0xF0)

	var prev, prevIncomplete, errVec archsimd.Uint8x16
	i := 0
	for ; i+16 <= len(b); i += 16 {
		cur := archsimd.LoadUint8x16(b[i:])
		if isASCIIVec16(cur) {
			errVec = errVec.Or(prevIncomplete)
			prev = cur
			prevIncomplete = archsimd.Uint8x16{}
			continue
		}
		prev1 := prev.ConcatWindow(cur, 15)
		prev2 := prev.ConcatWindow(cur, 14)
		prev3 := prev.ConcatWindow(cur, 13)

		sc := lutB1Hi.LookupOrZero(prev1.ShiftAllRight(4)).
			And(lutB1Lo.LookupOrZero(prev1.And(v0F))).
			And(lutB2Hi.LookupOrZero(cur.ShiftAllRight(4)))
		is34 := prev2.GreaterEqual(vE0).Or(prev3.GreaterEqual(vF0)).
			ToInt8x16().ToBits().And(v80)
		errVec = errVec.Or(sc.Xor(is34))

		prev = cur
		prevIncomplete = cur.SubSaturated(vIncomplete)
	}

	if rem := b[i:]; len(rem) > 0 {
		var tail [16]byte
		copy(tail[:], rem)
		cur := archsimd.LoadUint8x16Array(&tail)
		prev1 := prev.ConcatWindow(cur, 15)
		prev2 := prev.ConcatWindow(cur, 14)
		prev3 := prev.ConcatWindow(cur, 13)

		sc := lutB1Hi.LookupOrZero(prev1.ShiftAllRight(4)).
			And(lutB1Lo.LookupOrZero(prev1.And(v0F))).
			And(lutB2Hi.LookupOrZero(cur.ShiftAllRight(4)))
		is34 := prev2.GreaterEqual(vE0).Or(prev3.GreaterEqual(vF0)).
			ToInt8x16().ToBits().And(v80)
		errVec = errVec.Or(sc.Xor(is34))
	} else {
		errVec = errVec.Or(prevIncomplete)
	}

	return isZeroVec16(errVec)
}
