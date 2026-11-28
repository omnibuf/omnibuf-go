package wire

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func TestFixedWidthArraysBulkAndFallback(t *testing.T) {
	sizes := []int{0, 1, 7, 128, 2500} // 2500 * 8 = 20,000 B > Max2BContainerLen (16,383 B)

	for _, n := range sizes {
		u32s := make([]uint32, n)
		i32s := make([]int32, n)
		u64s := make([]uint64, n)
		i64s := make([]int64, n)
		f32s := make([]float32, n)
		f64s := make([]float64, n)
		ints := make([]int, n)
		for i := range n {
			u32s[i] = uint32(i)*2654435761 + 7
			i32s[i] = -int32(i)*1000003 + 13
			u64s[i] = uint64(i)*11400714819323198485 + 99
			i64s[i] = -int64(i)*1000000007 + 42
			f32s[i] = float32(i)*0.25 - 12.5
			f64s[i] = float64(i)*0.125 - 1024.75
			ints[i] = -i*3 + 1
		}
		if n >= 3 {
			f32s[0] = float32(math.Copysign(0, -1))
			f32s[1] = float32(math.Inf(1))
			f32s[2] = float32(math.Inf(-1))
			f64s[0] = math.Copysign(0, -1)
			f64s[1] = math.Inf(1)
			f64s[2] = math.Inf(-1)
		}

		// Verify wire-level parity against manual LittleEndian encoding.
		refEncode64 := func(vals []uint64, elem uint8) []byte {
			p := 0
			out := append([]byte(nil), 0, 0, elem)
			out = AppendVarint(out, uint64(len(vals)))
			for _, v := range vals {
				out = binary.LittleEndian.AppendUint64(out, v)
			}
			if d := len(out) - p; d <= 16385 {
				binary.LittleEndian.PutUint16(out[p:], uint16(d<<2-6))
				return out
			}
			return BackpatchContainerLen(out, p)
		}

		gotU64Wire := EncodeFixed64Arr(nil, u64s, WireFixed64)
		wantU64Wire := refEncode64(u64s, WireFixed64)
		if !bytes.Equal(gotU64Wire, wantU64Wire) {
			t.Fatalf("n=%d EncodeFixed64Arr wire mismatch (got %d B, want %d B)", n, len(gotU64Wire), len(wantU64Wire))
		}

		// Decode round-trips including appending onto non-empty dst.
		bodyOf := func(encoded []byte) []byte {
			blen, bn := DecodeVarint(encoded)
			if bn == 0 || int(blen) != len(encoded)-bn {
				t.Fatalf("bad encoded container header for n=%d", n)
			}
			return encoded[bn:]
		}

		gotU32, ok := AppendFixed32ArrBody([]uint32{99}, bodyOf(EncodeFixed32Arr(nil, u32s, WireFixed32)))
		if !ok || len(gotU32) != n+1 || gotU32[0] != 99 {
			t.Fatalf("n=%d AppendFixed32ArrBody failed", n)
		}
		for i := range n {
			if gotU32[i+1] != u32s[i] {
				t.Fatalf("n=%d u32[%d]: got %d, want %d", n, i, gotU32[i+1], u32s[i])
			}
		}

		gotI32, ok := AppendSfixed32ArrBody([]int32{-7}, bodyOf(EncodeFixed32Arr(nil, i32s, WireSfixed32)))
		if !ok || len(gotI32) != n+1 || gotI32[0] != -7 {
			t.Fatalf("n=%d AppendSfixed32ArrBody failed", n)
		}
		for i := range n {
			if gotI32[i+1] != i32s[i] {
				t.Fatalf("n=%d i32[%d]: got %d, want %d", n, i, gotI32[i+1], i32s[i])
			}
		}

		gotU64, ok := AppendFixed64ArrBody([]uint64{123}, bodyOf(gotU64Wire))
		if !ok || len(gotU64) != n+1 || gotU64[0] != 123 {
			t.Fatalf("n=%d AppendFixed64ArrBody failed", n)
		}
		for i := range n {
			if gotU64[i+1] != u64s[i] {
				t.Fatalf("n=%d u64[%d]: got %d, want %d", n, i, gotU64[i+1], u64s[i])
			}
		}

		gotI64, ok := AppendSfixed64ArrBody([]int64{-55}, bodyOf(EncodeFixed64Arr(nil, i64s, WireSfixed64)))
		if !ok || len(gotI64) != n+1 || gotI64[0] != -55 {
			t.Fatalf("n=%d AppendSfixed64ArrBody failed", n)
		}
		for i := range n {
			if gotI64[i+1] != i64s[i] {
				t.Fatalf("n=%d i64[%d]: got %d, want %d", n, i, gotI64[i+1], i64s[i])
			}
		}

		gotF32, ok := AppendFloat32ArrBody([]float32{1.5}, bodyOf(EncodeFloat32Arr(nil, f32s)))
		if !ok || len(gotF32) != n+1 || gotF32[0] != 1.5 {
			t.Fatalf("n=%d AppendFloat32ArrBody failed", n)
		}
		for i := range n {
			if math.Float32bits(gotF32[i+1]) != math.Float32bits(f32s[i]) {
				t.Fatalf("n=%d f32[%d]: got %x, want %x", n, i, math.Float32bits(gotF32[i+1]), math.Float32bits(f32s[i]))
			}
		}

		gotF64, ok := AppendFloat64ArrBody([]float64{-2.5}, bodyOf(EncodeFloat64Arr(nil, f64s)))
		if !ok || len(gotF64) != n+1 || gotF64[0] != -2.5 {
			t.Fatalf("n=%d AppendFloat64ArrBody failed", n)
		}
		for i := range n {
			if math.Float64bits(gotF64[i+1]) != math.Float64bits(f64s[i]) {
				t.Fatalf("n=%d f64[%d]: got %x, want %x", n, i, math.Float64bits(gotF64[i+1]), math.Float64bits(f64s[i]))
			}
		}

		// Mismatched width generic `[]int` (8B on 64-bit) with 32-bit sfixed32 must sign-extend via scalar fallback.
		gotInts, ok := AppendSfixed32ArrBody([]int(nil), bodyOf(EncodeFixed32Arr(nil, ints, WireSfixed32)))
		if !ok || len(gotInts) != n {
			t.Fatalf("n=%d AppendSfixed32ArrBody[int] failed", n)
		}
		for i := range n {
			if gotInts[i] != int(int32(ints[i])) {
				t.Fatalf("n=%d int[%d]: got %d, want %d", n, i, gotInts[i], int(int32(ints[i])))
			}
		}
	}
}

func BenchmarkEncodeFloat64Arr_1000(b *testing.B) {
	vals := make([]float64, 1000)
	for i := range vals {
		vals[i] = float64(i) * 0.125
	}
	buf := make([]byte, 0, 8192)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		buf = EncodeFloat64Arr(buf[:0], vals)
	}
}

func BenchmarkDecodeFloat64Arr_1000(b *testing.B) {
	vals := make([]float64, 1000)
	for i := range vals {
		vals[i] = float64(i) * 0.125
	}
	enc := EncodeFloat64Arr(nil, vals)
	_, bn := DecodeVarint(enc)
	body := enc[bn:]
	dst := make([]float64, 0, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var ok bool
		dst, ok = AppendFloat64ArrBody(dst[:0], body)
		if !ok {
			b.Fatal("decode failed")
		}
	}
}
