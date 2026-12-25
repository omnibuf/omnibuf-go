package wire

import (
	"slices"
	"strings"
	"testing"
)

func TestSIMDBoolArrayValidationAndDecode(t *testing.T) {
	for _, n := range []int{0, 1, 7, 8, 15, 16, 17, 31, 32, 33, 63, 64, 65, 128, 255, 256, 257, 513} {
		in := make([]bool, n)
		for i := range in {
			in[i] = (i*7+3)%3 == 0
		}
		enc := EncodeBoolArr(nil, in)
		// Strip container length prefix to obtain array body.
		_, ln := DecodeVarint(enc)
		body := enc[ln:]

		if !validateArrayBodyWithDepth(body, 1+VarintSize(uint64(n)), WireBoolFalse, n, 0) {
			t.Fatalf("n=%d: valid bool array rejected", n)
		}
		got, ok := AppendBoolArrBody(nil, body)
		if !ok || !slices.Equal(got, in) {
			t.Fatalf("n=%d: AppendBoolArrBody mismatch: ok=%v", n, ok)
		}

		// Corrupt every critical position (start, middle, end) with invalid bool byte 2..255.
		if n > 0 {
			headerLen := 1 + VarintSize(uint64(n))
			for _, badIdx := range []int{0, n / 2, n - 1} {
				bad := slices.Clone(body)
				bad[headerLen+badIdx] = 2
				if validateArrayBodyWithDepth(bad, headerLen, WireBoolFalse, n, 0) {
					t.Fatalf("n=%d badIdx=%d: invalid bool byte 2 accepted by validator", n, badIdx)
				}
				if _, ok := AppendBoolArrBody(nil, bad); ok {
					t.Fatalf("n=%d badIdx=%d: invalid bool byte 2 accepted by decoder", n, badIdx)
				}
				bad[headerLen+badIdx] = 0xFF
				if _, ok := AppendBoolArrBody(nil, bad); ok {
					t.Fatalf("n=%d badIdx=%d: invalid bool byte 0xFF accepted by decoder", n, badIdx)
				}
			}
		}
	}
}

func TestSIMDStringArrayASCIIFastPathAndFallback(t *testing.T) {
	// Pure ASCII arrays across lengths and counts.
	for _, count := range []int{0, 1, 4, 16, 64, 256} {
		items := make([]string, count)
		for i := range items {
			items[i] = strings.Repeat("a", (i%23)+1)
		}
		enc := EncodeStringArr(nil, items)
		_, ln := DecodeVarint(enc)
		body := enc[ln:]

		if !validateArrayBodyWithDepth(body, 1+VarintSize(uint64(count)), WireString, count, 0) {
			t.Fatalf("count=%d: valid ASCII string array rejected", count)
		}
		got, ok := AppendStringArrBody(nil, body, true)
		if !ok || !slices.Equal(got, items) {
			t.Fatalf("count=%d: AppendStringArrBody(zeroCopy=true) mismatch", count)
		}
		gotCopy, ok := AppendStringArrBody(nil, body, false)
		if !ok || !slices.Equal(gotCopy, items) {
			t.Fatalf("count=%d: AppendStringArrBody(zeroCopy=false) mismatch", count)
		}
	}

	// Mixed ASCII + valid UTF-8 + >63B strings (2-byte/high-bit length prefix).
	mixed := []string{
		"alpha", "beta", "gamma", "delta",
		strings.Repeat("x", 80),
		"café-世界-🚀",
		"omega",
	}
	enc := EncodeStringArr(nil, mixed)
	_, ln := DecodeVarint(enc)
	body := enc[ln:]
	got, ok := AppendStringArrBody(nil, body, false)
	if !ok || !slices.Equal(got, mixed) {
		t.Fatalf("mixed string array mismatch: ok=%v", ok)
	}

	// Invalid UTF-8 in a string array must still be rejected.
	badItems := []string{"alpha", "beta", "gamma", "delta", "bad-\xff-utf8", "omega"}
	badEnc := EncodeStringArr(nil, badItems)
	_, bln := DecodeVarint(badEnc)
	badBody := badEnc[bln:]
	if _, ok := AppendStringArrBody(nil, badBody, false); ok {
		t.Fatal("invalid UTF-8 string array accepted by decoder")
	}
	if validateArrayBodyWithDepth(badBody, 1+VarintSize(uint64(len(badItems))), WireString, len(badItems), 0) {
		t.Fatal("invalid UTF-8 string array accepted by validator")
	}
}

func TestSIMDVarintArrayDecodeAndValidate(t *testing.T) {
	// Pure 1-byte uint32 and int32 (ZigZag) arrays across SIMD boundaries.
	for _, n := range []int{0, 1, 7, 8, 15, 16, 17, 31, 32, 33, 64, 129, 512} {
		u32s := make([]uint32, n)
		i32s := make([]int32, n)
		for i := range n {
			u32s[i] = uint32(i % 128)
			i32s[i] = int32((i % 128) - 64)
		}
		uEnc := EncodeUintArr(nil, u32s)
		_, uln := DecodeVarint(uEnc)
		uBody := uEnc[uln:]
		if !validateArrayBodyWithDepth(uBody, 1+VarintSize(uint64(n)), WireUint, n, 0) {
			t.Fatalf("n=%d: valid uint32 array rejected", n)
		}
		gotU, ok := AppendUintArrBody[uint32](nil, uBody)
		if !ok || !slices.Equal(gotU, u32s) {
			t.Fatalf("n=%d: uint32 array mismatch", n)
		}

		sEnc := EncodeSintArr(nil, i32s)
		_, sln := DecodeVarint(sEnc)
		sBody := sEnc[sln:]
		if !validateArrayBodyWithDepth(sBody, 1+VarintSize(uint64(n)), WireSint, n, 0) {
			t.Fatalf("n=%d: valid sint32 array rejected", n)
		}
		gotS, ok := AppendSintArrBody[int32](nil, sBody)
		if !ok || !slices.Equal(gotS, i32s) {
			t.Fatalf("n=%d: sint32 array mismatch", n)
		}
	}

	// Mixed 1-byte, 2-byte, 4-byte, and 9-byte values interleaved with 1-byte runs.
	uMixed := make([]uint32, 200)
	sMixed := make([]int32, 200)
	for i := range uMixed {
		uMixed[i] = uint32(i % 120)
		sMixed[i] = int32((i % 120) - 60)
	}
	uMixed[0] = 500
	uMixed[25] = 100_000
	uMixed[99] = 0xFFFF_FFFF
	sMixed[1] = -500
	sMixed[33] = -100_000
	sMixed[100] = -1 << 31

	uEnc := EncodeUintArr(nil, uMixed)
	_, uln := DecodeVarint(uEnc)
	if gotU, ok := AppendUintArrBody[uint32](nil, uEnc[uln:]); !ok || !slices.Equal(gotU, uMixed) {
		t.Fatalf("mixed uint32 array mismatch: ok=%v", ok)
	}
	sEnc := EncodeSintArr(nil, sMixed)
	_, sln := DecodeVarint(sEnc)
	if gotS, ok := AppendSintArrBody[int32](nil, sEnc[sln:]); !ok || !slices.Equal(gotS, sMixed) {
		t.Fatalf("mixed sint32 array mismatch: ok=%v", ok)
	}
}

func BenchmarkSIMDArrayOps(b *testing.B) {
	bools := make([]bool, 1024)
	for i := range bools {
		bools[i] = i%3 == 0
	}
	boolEnc := EncodeBoolArr(nil, bools)
	_, bln := DecodeVarint(boolEnc)
	boolBody := boolEnc[bln:]

	strs := make([]string, 256)
	for i := range strs {
		strs[i] = "edge-fra-router-01"
	}
	strEnc := EncodeStringArr(nil, strs)
	_, sln := DecodeVarint(strEnc)
	strBody := strEnc[sln:]

	u32s := make([]uint32, 1024)
	i32s := make([]int32, 1024)
	for i := range u32s {
		u32s[i] = uint32(i % 128)
		i32s[i] = int32((i % 128) - 64)
	}
	uEnc := EncodeUintArr(nil, u32s)
	_, uln := DecodeVarint(uEnc)
	uBody := uEnc[uln:]
	sEnc := EncodeSintArr(nil, i32s)
	_, iln := DecodeVarint(sEnc)
	sBody := sEnc[iln:]

	b.Run("BoolArr_Decode_1024", func(b *testing.B) {
		b.SetBytes(int64(len(bools)))
		dst := make([]bool, 0, len(bools))
		for b.Loop() {
			var ok bool
			dst, ok = AppendBoolArrBody(dst[:0], boolBody)
			if !ok {
				b.Fatal("decode failed")
			}
		}
	})
	b.Run("BoolArr_Validate_1024", func(b *testing.B) {
		b.SetBytes(int64(len(bools)))
		hdrLen := 1 + VarintSize(uint64(len(bools)))
		for b.Loop() {
			if !validateArrayBodyWithDepth(boolBody, hdrLen, WireBoolFalse, len(bools), 0) {
				b.Fatal("validate failed")
			}
		}
	})
	b.Run("StringArr_DecodeZeroCopy_256", func(b *testing.B) {
		b.SetBytes(int64(len(strBody)))
		dst := make([]string, 0, len(strs))
		for b.Loop() {
			var ok bool
			dst, ok = AppendStringArrBody(dst[:0], strBody, true)
			if !ok {
				b.Fatal("decode failed")
			}
		}
	})
	b.Run("StringArr_Validate_256", func(b *testing.B) {
		b.SetBytes(int64(len(strBody)))
		hdrLen := 1 + VarintSize(uint64(len(strs)))
		for b.Loop() {
			if !validateArrayBodyWithDepth(strBody, hdrLen, WireString, len(strs), 0) {
				b.Fatal("validate failed")
			}
		}
	})
	b.Run("Uint32Arr_1B_Decode_1024", func(b *testing.B) {
		b.SetBytes(int64(len(u32s) * 4))
		dst := make([]uint32, 0, len(u32s))
		for b.Loop() {
			var ok bool
			dst, ok = AppendUintArrBody(dst[:0], uBody)
			if !ok {
				b.Fatal("decode failed")
			}
		}
	})
	b.Run("Sint32Arr_1B_Decode_1024", func(b *testing.B) {
		b.SetBytes(int64(len(i32s) * 4))
		dst := make([]int32, 0, len(i32s))
		for b.Loop() {
			var ok bool
			dst, ok = AppendSintArrBody(dst[:0], sBody)
			if !ok {
				b.Fatal("decode failed")
			}
		}
	})
	b.Run("Uint32Arr_1B_Validate_1024", func(b *testing.B) {
		b.SetBytes(int64(len(u32s)))
		hdrLen := 1 + VarintSize(uint64(len(u32s)))
		for b.Loop() {
			if !validateArrayBodyWithDepth(uBody, hdrLen, WireUint, len(u32s), 0) {
				b.Fatal("validate failed")
			}
		}
	})
}
