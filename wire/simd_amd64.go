//go:build go1.28 && amd64

package wire

import "simd/archsimd"

//go:noinline
func isASCIILong(b []byte) bool {
	if !hasAVX2 {
		return isASCIILongSWAR(b)
	}
	n := len(b)
	v80 := archsimd.BroadcastUint8x32(0x80)
	i := 0
	for n-i >= 128 {
		s := b[i : i+128 : i+128]
		v0 := archsimd.LoadUint8x32Array((*[32]byte)(s[0:32]))
		v1 := archsimd.LoadUint8x32Array((*[32]byte)(s[32:64]))
		v2 := archsimd.LoadUint8x32Array((*[32]byte)(s[64:96]))
		v3 := archsimd.LoadUint8x32Array((*[32]byte)(s[96:128]))
		if !v0.Or(v1).Or(v2.Or(v3)).And(v80).IsZero() {
			return false
		}
		i += 128
	}
	var acc archsimd.Uint8x32
	for ; i+32 <= n; i += 32 {
		acc = acc.Or(archsimd.LoadUint8x32(b[i:]))
	}
	if i < n && n >= 32 {
		acc = acc.Or(archsimd.LoadUint8x32(b[n-32:]))
	}
	return acc.And(v80).IsZero()
}

func validBoolBytes(b []byte) bool {
	if !hasAVX2 || len(b) < 32 {
		return validBoolBytesSWAR(b)
	}
	n := len(b)
	vFE := archsimd.BroadcastUint8x32(0xFE)
	i := 0
	for n-i >= 128 {
		s := b[i : i+128 : i+128]
		v0 := archsimd.LoadUint8x32Array((*[32]byte)(s[0:32]))
		v1 := archsimd.LoadUint8x32Array((*[32]byte)(s[32:64]))
		v2 := archsimd.LoadUint8x32Array((*[32]byte)(s[64:96]))
		v3 := archsimd.LoadUint8x32Array((*[32]byte)(s[96:128]))
		if !v0.Or(v1).Or(v2.Or(v3)).And(vFE).IsZero() {
			return false
		}
		i += 128
	}
	var acc archsimd.Uint8x32
	for ; i+32 <= n; i += 32 {
		acc = acc.Or(archsimd.LoadUint8x32(b[i:]))
	}
	if i < n {
		acc = acc.Or(archsimd.LoadUint8x32(b[n-32:]))
	}
	return acc.And(vFE).IsZero()
}

func validate1BVarintsPrefix(b []byte, count int) int {
	limit := min(len(b), count)
	if !hasAVX2 || limit < 32 {
		return validate1BVarintsPrefixSWAR(b, count)
	}
	v01 := archsimd.BroadcastUint8x32(1)
	i := 0
	for i+128 <= limit {
		s := b[i : i+128 : i+128]
		a := archsimd.LoadUint8x32Array((*[32]byte)(s[0:32])).
			And(archsimd.LoadUint8x32Array((*[32]byte)(s[32:64]))).
			And(archsimd.LoadUint8x32Array((*[32]byte)(s[64:96]))).
			And(archsimd.LoadUint8x32Array((*[32]byte)(s[96:128])))
		if !v01.AndNot(a).IsZero() {
			break
		}
		i += 128
	}
	for i+32 <= limit {
		v := archsimd.LoadUint8x32(b[i:])
		if !v01.AndNot(v).IsZero() {
			break
		}
		i += 32
	}
	return i + validate1BVarintsPrefixSWAR(b[i:], count-i)
}

func decode1BVarintsUint32(src []byte, dst []uint32) int {
	limit := min(len(src), len(dst))
	if !hasAVX2 || limit < 32 {
		return decode1BVarintsUint32SWAR(src, dst)
	}
	v01 := archsimd.BroadcastUint8x32(1)
	v7F := archsimd.BroadcastUint8x32(0x7F)
	i := 0
	for i+32 <= limit {
		v := archsimd.LoadUint8x32(src[i:])
		if !v01.AndNot(v).IsZero() {
			break
		}
		u := v.ReshapeToUint16s().ShiftAllRight(1).ReshapeToUint8s().And(v7F)
		uShift8 := u.ConcatWindowGrouped(u, 8)
		d := dst[i : i+32 : i+32]
		u.ExtendToUint32().Store(d[0:8])
		uShift8.ExtendToUint32().Store(d[8:16])
		u.HiToLo().ExtendToUint32().Store(d[16:24])
		uShift8.HiToLo().ExtendToUint32().Store(d[24:32])
		i += 32
	}
	return i + decode1BVarintsUint32SWAR(src[i:], dst[i:])
}

func decode1BVarintsInt32(src []byte, dst []int32) int {
	limit := min(len(src), len(dst))
	if !hasAVX2 || limit < 32 {
		return decode1BVarintsInt32SWAR(src, dst)
	}
	v01 := archsimd.BroadcastUint8x32(1)
	v7F := archsimd.BroadcastUint8x32(0x7F)
	v3F := archsimd.BroadcastUint8x32(0x3F)
	i := 0
	for i+32 <= limit {
		v := archsimd.LoadUint8x32(src[i:])
		if !v01.AndNot(v).IsZero() {
			break
		}
		u := v.ReshapeToUint16s().ShiftAllRight(1).ReshapeToUint8s().And(v7F)
		uShift8 := u.ConcatWindowGrouped(u, 8)

		m0 := u.And(v01).BitsToInt8().Neg()
		s0 := u.ReshapeToUint16s().ShiftAllRight(1).ReshapeToUint8s().And(v3F).BitsToInt8().Xor(m0)

		m1 := uShift8.And(v01).BitsToInt8().Neg()
		s1 := uShift8.ReshapeToUint16s().ShiftAllRight(1).ReshapeToUint8s().And(v3F).BitsToInt8().Xor(m1)

		d := dst[i : i+32 : i+32]
		s0.ExtendToInt32().Store(d[0:8])
		s1.ExtendToInt32().Store(d[8:16])
		s0.HiToLo().ExtendToInt32().Store(d[16:24])
		s1.HiToLo().ExtendToInt32().Store(d[24:32])
		i += 32
	}
	return i + decode1BVarintsInt32SWAR(src[i:], dst[i:])
}
