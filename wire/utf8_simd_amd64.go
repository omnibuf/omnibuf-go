//go:build go1.28 && amd64

package wire

import (
	"encoding/binary"
	"simd/archsimd"
	"unicode/utf8"
)

var hasAVX2 = archsimd.X86.AVX2()

// Keiser-Lemire UTF-8 lookup tables duplicated into both 128-bit lanes for AVX2 VPSHUFB.
var (
	utf8B1Hi32 = [32]uint8{
		0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02,
		0x80, 0x80, 0x80, 0x80, 0x21, 0x01, 0x15, 0x49,
		0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02, 0x02,
		0x80, 0x80, 0x80, 0x80, 0x21, 0x01, 0x15, 0x49,
	}
	utf8B1Lo32 = [32]uint8{
		0xE7, 0xA3, 0x83, 0x83, 0x8B, 0xCB, 0xCB, 0xCB,
		0xCB, 0xCB, 0xCB, 0xCB, 0xCB, 0xDB, 0xCB, 0xCB,
		0xE7, 0xA3, 0x83, 0x83, 0x8B, 0xCB, 0xCB, 0xCB,
		0xCB, 0xCB, 0xCB, 0xCB, 0xCB, 0xDB, 0xCB, 0xCB,
	}
	utf8B2Hi32 = [32]uint8{
		0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
		0xE6, 0xAE, 0xBA, 0xBA, 0x01, 0x01, 0x01, 0x01,
		0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
		0xE6, 0xAE, 0xBA, 0xBA, 0x01, 0x01, 0x01, 0x01,
	}
	utf8Incomplete32 = [32]uint8{
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xEF, 0xDF, 0xBF,
	}
)

func validUTF8Long(b []byte) bool {
	if !hasAVX2 {
		return validUTF8LongSWAR(b)
	}
	v80 := archsimd.BroadcastUint8x32(0x80)
	i := 0
	for len(b)-i >= 128 {
		s := b[i : i+128 : i+128]
		v0 := archsimd.LoadUint8x32Array((*[32]byte)(s[0:32]))
		v1 := archsimd.LoadUint8x32Array((*[32]byte)(s[32:64]))
		v2 := archsimd.LoadUint8x32Array((*[32]byte)(s[64:96]))
		v3 := archsimd.LoadUint8x32Array((*[32]byte)(s[96:128]))
		if !v0.Or(v1).Or(v2).Or(v3).And(v80).IsZero() {
			return validUTF8SIMD32(b[i:])
		}
		i += 128
	}
	rem := b[i:]
	if len(rem) >= 32 {
		var acc archsimd.Uint8x32
		j := 0
		for ; j+32 <= len(rem); j += 32 {
			acc = acc.Or(archsimd.LoadUint8x32(rem[j:]))
		}
		acc = acc.Or(archsimd.LoadUint8x32(rem[len(rem)-32:]))
		if acc.And(v80).IsZero() {
			return true
		}
		return validUTF8SIMD32(rem)
	}
	if len(rem) >= 8 {
		var bits uint64
		for j := 0; j < len(rem)-8; j += 8 {
			bits |= binary.LittleEndian.Uint64(rem[j:])
		}
		bits |= binary.LittleEndian.Uint64(rem[len(rem)-8:])
		if bits&0x8080808080808080 == 0 {
			return true
		}
	}
	return utf8.Valid(rem)
}

func validUTF8NonASCII(b []byte) bool {
	if !hasAVX2 || len(b) < 32 {
		return utf8.Valid(b)
	}
	return validUTF8SIMD32(b)
}

func validUTF8SIMD32(b []byte) bool {
	lutB1Hi := archsimd.LoadUint8x32Array(&utf8B1Hi32)
	lutB1Lo := archsimd.LoadUint8x32Array(&utf8B1Lo32)
	lutB2Hi := archsimd.LoadUint8x32Array(&utf8B2Hi32)
	vIncomplete := archsimd.LoadUint8x32Array(&utf8Incomplete32)
	v0F := archsimd.BroadcastUint8x32(0x0F)
	v80 := archsimd.BroadcastUint8x32(0x80)
	vDF := archsimd.BroadcastUint8x32(0xDF)
	vEF := archsimd.BroadcastUint8x32(0xEF)
	var zeroI8 archsimd.Int8x32

	var prev, prevIncomplete, errVec archsimd.Uint8x32
	i := 0
	for ; i+32 <= len(b); i += 32 {
		cur := archsimd.LoadUint8x32(b[i:])
		if cur.And(v80).IsZero() {
			errVec = errVec.Or(prevIncomplete)
			prev = cur
			prevIncomplete = archsimd.Uint8x32{}
			continue
		}
		prevHiCurLo := prev.HiToLo().SetHi(cur.Lo())
		prev1 := prevHiCurLo.ConcatWindowGrouped(cur, 15)
		prev2 := prevHiCurLo.ConcatWindowGrouped(cur, 14)
		prev3 := prevHiCurLo.ConcatWindowGrouped(cur, 13)

		p1Hi := prev1.ReshapeToUint16s().ShiftAllRight(4).ReshapeToUint8s().And(v0F)
		p1Lo := prev1.And(v0F)
		cHi := cur.ReshapeToUint16s().ShiftAllRight(4).ReshapeToUint8s().And(v0F)

		sc := lutB1Hi.LookupModOrZeroGrouped(p1Hi.BitsToInt8()).
			And(lutB1Lo.LookupModOrZeroGrouped(p1Lo.BitsToInt8())).
			And(lutB2Hi.LookupModOrZeroGrouped(cHi.BitsToInt8()))
		is34 := prev2.SubSaturated(vDF).Or(prev3.SubSaturated(vEF)).
			BitsToInt8().Greater(zeroI8).ToInt8x32().ToBits().And(v80)
		errVec = errVec.Or(sc.Xor(is34))

		prev = cur
		prevIncomplete = cur.SubSaturated(vIncomplete)
	}

	if rem := b[i:]; len(rem) > 0 {
		var tail [32]byte
		copy(tail[:], rem)
		cur := archsimd.LoadUint8x32Array(&tail)
		prevHiCurLo := prev.HiToLo().SetHi(cur.Lo())
		prev1 := prevHiCurLo.ConcatWindowGrouped(cur, 15)
		prev2 := prevHiCurLo.ConcatWindowGrouped(cur, 14)
		prev3 := prevHiCurLo.ConcatWindowGrouped(cur, 13)

		p1Hi := prev1.ReshapeToUint16s().ShiftAllRight(4).ReshapeToUint8s().And(v0F)
		p1Lo := prev1.And(v0F)
		cHi := cur.ReshapeToUint16s().ShiftAllRight(4).ReshapeToUint8s().And(v0F)

		sc := lutB1Hi.LookupModOrZeroGrouped(p1Hi.BitsToInt8()).
			And(lutB1Lo.LookupModOrZeroGrouped(p1Lo.BitsToInt8())).
			And(lutB2Hi.LookupModOrZeroGrouped(cHi.BitsToInt8()))
		is34 := prev2.SubSaturated(vDF).Or(prev3.SubSaturated(vEF)).
			BitsToInt8().Greater(zeroI8).ToInt8x32().ToBits().And(v80)
		errVec = errVec.Or(sc.Xor(is34))
	} else {
		errVec = errVec.Or(prevIncomplete)
	}

	return errVec.IsZero()
}
