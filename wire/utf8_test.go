package wire

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"unicode/utf8"
)

func TestValidUTF8MatchesStandardLibrary(t *testing.T) {
	check := func(b []byte) {
		t.Helper()
		want := utf8.Valid(b)
		if got := ValidUTF8(b); got != want {
			t.Fatalf("ValidUTF8(%x) = %v, want %v", b, got, want)
		}
		if got := ValidUTF8String(string(b)); got != want {
			t.Fatalf("ValidUTF8String(%x) = %v, want %v", b, got, want)
		}
	}
	check(nil)
	// Exercise word-load boundaries, overlap, 64-byte chunks, and every possible
	// non-ASCII byte at every position, including the final byte.
	for n := 0; n <= 144; n++ {
		b := bytes.Repeat([]byte{'a'}, n)
		check(b)
		for i := range b {
			for c := 128; c <= 255; c++ {
				b[i] = byte(c)
				check(b)
			}
			b[i] = 'a'
		}
		for _, suffix := range []string{"é", "世界", "🚀", "\xc0\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xe2\x82"} {
			check(append(bytes.Clone(b), suffix...))
			check(append([]byte(suffix), b...))
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		b := make([]byte, rng.IntN(4096))
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		check(b)
	}
	// Exercise chunk-boundary multi-byte sequences (16B, 32B, 64B, 128B),
	// including truncated sequences right before an all-ASCII chunk.
	for _, boundary := range []int{16, 32, 64, 128} {
		for _, seq := range []string{"é", "世界", "🚀", "\xc3", "\xe4\xb8", "\xf0\x9f\x9a", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xc0\x80", "\xf0\x80\x80\x80"} {
			for shift := -4; shift <= 4; shift++ {
				pos := boundary + shift
				if pos < 0 {
					continue
				}
				prefix := bytes.Repeat([]byte{'a'}, pos)
				suffix := bytes.Repeat([]byte{'b'}, 64)
				buf := append(append(prefix, seq...), suffix...)
				check(buf)
				check(buf[:pos+len(seq)])
			}
		}
	}
}

func validUTF8SWARBench(b []byte) bool {
	n := len(b)
	switch {
	case n > 64:
		return validUTF8LongSWAR(b)
	case n >= 8:
		var bits uint64
		for i := 0; i < n-8; i += 8 {
			bits |= uint64(b[i]) | uint64(b[i+1])<<8 | uint64(b[i+2])<<16 | uint64(b[i+3])<<24 |
				uint64(b[i+4])<<32 | uint64(b[i+5])<<40 | uint64(b[i+6])<<48 | uint64(b[i+7])<<56
		}
		tail := b[n-8:]
		bits |= uint64(tail[0]) | uint64(tail[1])<<8 | uint64(tail[2])<<16 | uint64(tail[3])<<24 |
			uint64(tail[4])<<32 | uint64(tail[5])<<40 | uint64(tail[6])<<48 | uint64(tail[7])<<56
		if bits&0x8080808080808080 == 0 {
			return true
		}
	}
	return utf8.Valid(b)
}

func BenchmarkValidUTF8(b *testing.B) {
	makeCorpus := func(unit string, size int) []byte {
		out := make([]byte, 0, size+len(unit))
		for len(out) < size {
			out = append(out, unit...)
		}
		return out[:size]
	}
	// Keep valid UTF-8 boundaries when slicing multi-byte units.
	makeValidCorpus := func(unit string, target int) []byte {
		reps := max(1, target/len(unit))
		return bytes.Repeat([]byte(unit), reps)
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"ASCII_16B", makeCorpus("abcdefgh12345678", 16)},
		{"ASCII_64B", makeCorpus("abcdefgh12345678", 64)},
		{"ASCII_256B", makeCorpus("abcdefgh12345678", 256)},
		{"ASCII_4KB", makeCorpus("abcdefgh12345678", 4096)},
		{"ASCII_64KB", makeCorpus("abcdefgh12345678", 65536)},
		{"MixedUTF8_64B", makeValidCorpus("hello-世界-café-", 64)},
		{"MixedUTF8_512B", makeValidCorpus("hello-世界-café-🚀-", 512)},
		{"MixedUTF8_4KB", makeValidCorpus("hello-世界-café-🚀-", 4096)},
		{"CJK_512B", makeValidCorpus("日本語テキスト検証用文字列", 512)},
		{"CJK_4KB", makeValidCorpus("日本語テキスト検証用文字列", 4096)},
		{"Emoji_4KB", makeValidCorpus("🚀🔥⚡🧪📦", 4096)},
	}

	for _, tc := range cases {
		if !ValidUTF8(tc.data) || !utf8.Valid(tc.data) {
			b.Fatalf("benchmark corpus %s is not valid UTF-8", tc.name)
		}
		b.Run(tc.name+"/ValidUTF8", func(b *testing.B) {
			b.SetBytes(int64(len(tc.data)))
			var sink bool
			for b.Loop() {
				sink = ValidUTF8(tc.data)
			}
			if !sink {
				b.Fatal("unexpected false")
			}
		})
		b.Run(tc.name+"/SWAR", func(b *testing.B) {
			b.SetBytes(int64(len(tc.data)))
			var sink bool
			for b.Loop() {
				sink = validUTF8SWARBench(tc.data)
			}
			if !sink {
				b.Fatal("unexpected false")
			}
		})
		b.Run(tc.name+"/Stdlib", func(b *testing.B) {
			b.SetBytes(int64(len(tc.data)))
			var sink bool
			for b.Loop() {
				sink = utf8.Valid(tc.data)
			}
			if !sink {
				b.Fatal("unexpected false")
			}
		})
	}
}

func FuzzValidUTF8(f *testing.F) {
	for _, seed := range []string{"", "ASCII", "eu-central-1", "世界🚀", "\xff", "\xc0\x80", "aaaaaaaaaaaaaaa\xe2\x82"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if got, want := ValidUTF8(b), utf8.Valid(b); got != want {
			t.Fatalf("ValidUTF8(%x) = %v, want %v", b, got, want)
		}
	})
}

func TestIsASCII(t *testing.T) {
	refASCII := func(b []byte) bool {
		for _, c := range b {
			if c >= utf8.RuneSelf {
				return false
			}
		}
		return true
	}
	check := func(b []byte) {
		t.Helper()
		want := refASCII(b)
		if got := IsASCII(b); got != want {
			t.Fatalf("IsASCII(%x) = %v, want %v", b, got, want)
		}
	}

	check(nil)
	check([]byte{})
	check([]byte{0x00, 0x7f})
	for _, nonASCII := range []string{"é", "世界", "🚀", "\x80", "\xff"} {
		if IsASCII([]byte(nonASCII)) {
			t.Fatalf("IsASCII(%q) = true, want false", nonASCII)
		}
	}

	// Exhaustively test every length across 8-byte word and overlap boundaries,
	// placing a high-bit byte at every possible index.
	for n := 0; n <= 144; n++ {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i & 0x7f)
		}
		check(b)
		for i := range b {
			orig := b[i]
			for _, hi := range []byte{0x80, 0x81, 0xc2, 0xfe, 0xff} {
				b[i] = hi
				check(b)
			}
			b[i] = orig
		}
	}

	rng := rand.New(rand.NewPCG(3, 5))
	for range 1000 {
		b := make([]byte, rng.IntN(512))
		for i := range b {
			b[i] = byte(rng.Uint32() & 0x7f)
		}
		check(b)
		if len(b) > 0 {
			b[rng.IntN(len(b))] |= 0x80
			check(b)
		}
	}
}
