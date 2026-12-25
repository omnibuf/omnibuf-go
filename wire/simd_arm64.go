//go:build go1.28 && arm64

package wire

import (
	"encoding/binary"
	"simd/archsimd"
)

//go:noinline
func isASCIILong(b []byte) bool {
	n := len(b)
	i := 0
	for n-i >= 256 {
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
			return false
		}
		i += 256
	}
	var acc archsimd.Uint8x16
	for ; i+64 <= n; i += 64 {
		s := b[i : i+64 : i+64]
		acc = acc.Or(archsimd.LoadUint8x16Array((*[16]byte)(s[0:16])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[16:32])))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[32:48])).
				Or(archsimd.LoadUint8x16Array((*[16]byte)(s[48:64]))))
	}
	for ; i+16 <= n; i += 16 {
		acc = acc.Or(archsimd.LoadUint8x16(b[i:]))
	}
	if i < n && n >= 16 {
		acc = acc.Or(archsimd.LoadUint8x16(b[n-16:]))
	}
	return isASCIIVec16(acc)
}

func validBoolBytes(b []byte) bool {
	n := len(b)
	if n < 16 {
		return validBoolBytesSWAR(b)
	}
	i := 0
	for n-i >= 256 {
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
		if a0.Or(a1).Or(a2.Or(a3)).ReduceMax() > 1 {
			return false
		}
		i += 256
	}
	var acc archsimd.Uint8x16
	for ; i+64 <= n; i += 64 {
		s := b[i : i+64 : i+64]
		acc = acc.Or(archsimd.LoadUint8x16Array((*[16]byte)(s[0:16])).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[16:32])))).
			Or(archsimd.LoadUint8x16Array((*[16]byte)(s[32:48])).
				Or(archsimd.LoadUint8x16Array((*[16]byte)(s[48:64]))))
	}
	for ; i+16 <= n; i += 16 {
		acc = acc.Or(archsimd.LoadUint8x16(b[i:]))
	}
	if i < n {
		acc = acc.Or(archsimd.LoadUint8x16(b[n-16:]))
	}
	return acc.ReduceMax() <= 1
}

func validate1BVarintsPrefix(b []byte, count int) int {
	limit := min(len(b), count)
	if limit < 16 {
		return validate1BVarintsPrefixSWAR(b, count)
	}
	v01 := archsimd.BroadcastUint8x16(1)
	i := 0
	for i+64 <= limit {
		s := b[i : i+64 : i+64]
		a := archsimd.LoadUint8x16Array((*[16]byte)(s[0:16])).
			And(archsimd.LoadUint8x16Array((*[16]byte)(s[16:32]))).
			And(archsimd.LoadUint8x16Array((*[16]byte)(s[32:48]))).
			And(archsimd.LoadUint8x16Array((*[16]byte)(s[48:64])))
		if a.And(v01).ReduceMin() == 0 {
			break
		}
		i += 64
	}
	for i+16 <= limit {
		v := archsimd.LoadUint8x16(b[i:])
		if v.And(v01).ReduceMin() == 0 {
			break
		}
		i += 16
	}
	return i
}

func decode1BVarintsUint32(src []byte, dst []uint32) int {
	limit := min(len(src), len(dst))
	if limit < 16 {
		return decode1BVarintsUint32SWAR(src, dst)
	}
	v01 := archsimd.BroadcastUint8x16(1)
	i := 0
	for i+16 <= limit {
		v := archsimd.LoadUint8x16(src[i:])
		if v.And(v01).ReduceMin() == 0 {
			break
		}
		u := v.ShiftAllRight(1)
		lo16 := u.ExtendToUint16()
		hi16 := u.HiToLo().ExtendToUint16()
		d := dst[i : i+16 : i+16]
		lo16.ExtendToUint32().Store(d[0:4])
		lo16.HiToLo().ExtendToUint32().Store(d[4:8])
		hi16.ExtendToUint32().Store(d[8:12])
		hi16.HiToLo().ExtendToUint32().Store(d[12:16])
		i += 16
	}
	if i+8 <= limit && binary.LittleEndian.Uint64(src[i:])&0x0101010101010101 == 0x0101010101010101 {
		i += decode1BVarintsUint32SWAR(src[i:], dst[i:])
	}
	return i
}

func decode1BVarintsInt32(src []byte, dst []int32) int {
	limit := min(len(src), len(dst))
	if limit < 16 {
		return decode1BVarintsInt32SWAR(src, dst)
	}
	v01 := archsimd.BroadcastUint8x16(1)
	i := 0
	for i+16 <= limit {
		v := archsimd.LoadUint8x16(src[i:])
		if v.And(v01).ReduceMin() == 0 {
			break
		}
		u := v.ShiftAllRight(1)
		mask := u.And(v01).BitsToInt8().Neg()
		s8 := u.ShiftAllRight(1).BitsToInt8().Xor(mask)
		lo16 := s8.ExtendToInt16()
		hi16 := s8.HiToLo().ExtendToInt16()
		d := dst[i : i+16 : i+16]
		lo16.ExtendToInt32().Store(d[0:4])
		lo16.HiToLo().ExtendToInt32().Store(d[4:8])
		hi16.ExtendToInt32().Store(d[8:12])
		hi16.HiToLo().ExtendToInt32().Store(d[12:16])
		i += 16
	}
	if i+8 <= limit && binary.LittleEndian.Uint64(src[i:])&0x0101010101010101 == 0x0101010101010101 {
		i += decode1BVarintsInt32SWAR(src[i:], dst[i:])
	}
	return i
}
