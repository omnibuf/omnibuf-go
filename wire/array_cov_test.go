package wire

import (
	"bytes"
	"math"
	"slices"
	"testing"
)

func TestAppendArrayHeaderAndEncodeBytesArr(t *testing.T) {
	dst, pos := AppendArrayHeader(nil, WireUint, 3)
	dst = AppendVarint(dst, 1)
	dst = AppendVarint(dst, 2)
	dst = AppendVarint(dst, 3)
	dst = BackpatchContainerLen(dst, pos)

	bodyLen, n := DecodeVarint(dst)
	if n == 0 || int(bodyLen) != len(dst)-n {
		t.Fatalf("unexpected container len: bodyLen=%d n=%d total=%d", bodyLen, n, len(dst))
	}
	got, ok := AppendUintArrBody[uint32](nil, dst[n:])
	if !ok || !slices.Equal(got, []uint32{1, 2, 3}) {
		t.Fatalf("AppendUintArrBody = (%v, %v), want ([1 2 3], true)", got, ok)
	}

	items := [][]byte{[]byte("alpha"), {}, []byte{0x00, 0xff, 0x7f}}
	enc := EncodeBytesArr(nil, items)
	bLen, bn := DecodeVarint(enc)
	if bn == 0 || int(bLen) != len(enc)-bn {
		t.Fatalf("EncodeBytesArr invalid len: %d %d", bLen, bn)
	}

	// Copy mode
	dec, ok := AppendBytesArrBody(nil, enc[bn:], false)
	if !ok || len(dec) != len(items) {
		t.Fatalf("AppendBytesArrBody(copy) = (%v, %v)", dec, ok)
	}
	for i := range items {
		if !bytes.Equal(dec[i], items[i]) {
			t.Fatalf("item %d: got %x, want %x", i, dec[i], items[i])
		}
	}

	// Zero-copy mode
	decZC, ok := AppendBytesArrBody(nil, enc[bn:], true)
	if !ok || len(decZC) != len(items) {
		t.Fatalf("AppendBytesArrBody(zeroCopy) = (%v, %v)", decZC, ok)
	}
	for i := range items {
		if !bytes.Equal(decZC[i], items[i]) {
			t.Fatalf("zc item %d: got %x, want %x", i, decZC[i], items[i])
		}
	}

	// Large EncodeBytesArr (>16385 bytes) to exercise BackpatchContainerLen branch
	big := [][]byte{bytes.Repeat([]byte("x"), 17000)}
	encBig := EncodeBytesArr(nil, big)
	bigLen, bigN := DecodeVarint(encBig)
	if bigN == 0 || int(bigLen) != len(encBig)-bigN {
		t.Fatalf("EncodeBytesArr(big) invalid len: %d %d", bigLen, bigN)
	}
	decBig, ok := AppendBytesArrBody(nil, encBig[bigN:], false)
	if !ok || len(decBig) != 1 || !bytes.Equal(decBig[0], big[0]) {
		t.Fatalf("AppendBytesArrBody(big) failed: ok=%v len=%d", ok, len(decBig))
	}
}

func TestAppendBytesArrBodyMalformed(t *testing.T) {
	cases := [][]byte{
		nil,
		{WireBytes},
		{WireString, 1},                 // wrong elem type
		{WireBytes, 0x00},               // truncated varint count
		{WireBytes, (10 << 1) | 1},      // count > remaining
		{WireBytes, (1 << 1) | 1, 0x00}, // truncated item len
		{WireBytes, (1 << 1) | 1, (5 << 1) | 1, 'a'},      // item len > remaining
		{WireBytes, (1 << 1) | 1, (1 << 1) | 1, 'a', 'b'}, // trailing byte
	}
	for i, body := range cases {
		if _, ok := AppendBytesArrBody(nil, body, false); ok {
			t.Fatalf("case %d: expected failure, got ok=true", i)
		}
	}
}

func TestEncoderArrayWriteReadAndCountedLen(t *testing.T) {
	var e Encoder
	strs := []string{"hello", "world", "omnibuf", "wire", "testing-ascii-fast-path"}
	u32s := []uint32{0, 1, 2, 3, 4, 5, 6, 7, 300, 1 << 20}
	sints := []int64{-1000, -1, 0, 1, 42, 1 << 40}
	f32s := []float32{-1.5, 0, 3.25, float32(math.Pi)}
	f64s := []float64{-2.5, 0, 6.75, math.E}

	e.WriteStringArr(1, strs)
	e.WriteUint32Arr(2, u32s)
	e.WriteSintArr(3, sints)
	e.WriteFloat32Arr(4, f32s)
	e.WriteFloat64Arr(5, f64s)

	// Add raw-encoded arrays for remaining Append*Arr helpers
	e.writeTag(6, WireArray)
	e.WriteRaw(EncodeBytesArr(nil, [][]byte{[]byte("a"), []byte("bc")}))
	e.writeTag(7, WireArray)
	e.WriteRaw(EncodeBoolArr(nil, []bool{true, false, true}))
	e.writeTag(8, WireArray)
	e.WriteRaw(EncodeUintArr(nil, []uint64{10, 20, 30}))
	e.writeTag(9, WireArray)
	e.WriteRaw(EncodeSintArr(nil, []int32{-5, 0, 5}))
	e.writeTag(10, WireArray)
	e.WriteRaw(EncodeFixed32Arr(nil, []uint32{11, 22}, WireFixed32))
	e.writeTag(11, WireArray)
	e.WriteRaw(EncodeFixed64Arr(nil, []uint64{111, 222}, WireFixed64))
	e.writeTag(12, WireArray)
	e.WriteRaw(EncodeFixed32Arr(nil, []int32{-11, 22}, WireSfixed32))
	e.writeTag(13, WireArray)
	e.WriteRaw(EncodeFixed64Arr(nil, []int64{-111, 222}, WireSfixed64))

	pkt := e.Finish()

	// ReadStringArr & AppendStringArrZeroCopy
	gotStrs, ok := ReadStringArr(pkt, 1)
	if !ok || !slices.Equal(gotStrs, strs) {
		t.Fatalf("ReadStringArr = (%v, %v), want %v", gotStrs, ok, strs)
	}
	gotStrsZC := AppendStringArrZeroCopy([]string{"prefix"}, pkt, 1)
	if !slices.Equal(gotStrsZC, append([]string{"prefix"}, strs...)) {
		t.Fatalf("AppendStringArrZeroCopy = %v", gotStrsZC)
	}

	// ReadUint32Arr & AppendUint32Arr
	gotU32, ok := ReadUint32Arr(pkt, 2)
	if !ok || !slices.Equal(gotU32, u32s) {
		t.Fatalf("ReadUint32Arr = (%v, %v)", gotU32, ok)
	}
	gotU32App := AppendUint32Arr([]uint32{99}, pkt, 2)
	if !slices.Equal(gotU32App, append([]uint32{99}, u32s...)) {
		t.Fatalf("AppendUint32Arr = %v", gotU32App)
	}

	// ReadSintArr & AppendSint64Arr
	gotSints, ok := ReadSintArr(pkt, 3)
	if !ok || !slices.Equal(gotSints, sints) {
		t.Fatalf("ReadSintArr = (%v, %v)", gotSints, ok)
	}
	if got := AppendSint64Arr(nil, pkt, 3); !slices.Equal(got, sints) {
		t.Fatalf("AppendSint64Arr = %v", got)
	}

	// ReadFloat32Arr & AppendFloat32Arr
	gotF32, ok := ReadFloat32Arr(pkt, 4)
	if !ok || !slices.Equal(gotF32, f32s) {
		t.Fatalf("ReadFloat32Arr = (%v, %v)", gotF32, ok)
	}
	if got := AppendFloat32Arr(nil, pkt, 4); !slices.Equal(got, f32s) {
		t.Fatalf("AppendFloat32Arr = %v", got)
	}

	// ReadFloat64Arr & AppendFloat64Arr
	gotF64, ok := ReadFloat64Arr(pkt, 5)
	if !ok || !slices.Equal(gotF64, f64s) {
		t.Fatalf("ReadFloat64Arr = (%v, %v)", gotF64, ok)
	}
	if got := AppendFloat64Arr(nil, pkt, 5); !slices.Equal(got, f64s) {
		t.Fatalf("AppendFloat64Arr = %v", got)
	}

	// Remaining Append*Arr helpers
	if got := AppendBytesArr(nil, pkt, 6, false); len(got) != 2 || !bytes.Equal(got[0], []byte("a")) || !bytes.Equal(got[1], []byte("bc")) {
		t.Fatalf("AppendBytesArr = %v", got)
	}
	if got := AppendBoolArr(nil, pkt, 7); !slices.Equal(got, []bool{true, false, true}) {
		t.Fatalf("AppendBoolArr = %v", got)
	}
	if got := AppendUint64Arr(nil, pkt, 8); !slices.Equal(got, []uint64{10, 20, 30}) {
		t.Fatalf("AppendUint64Arr = %v", got)
	}
	if got := AppendSint32Arr(nil, pkt, 9); !slices.Equal(got, []int32{-5, 0, 5}) {
		t.Fatalf("AppendSint32Arr = %v", got)
	}
	if got := AppendFixed32Arr(nil, pkt, 10); !slices.Equal(got, []uint32{11, 22}) {
		t.Fatalf("AppendFixed32Arr = %v", got)
	}
	if got := AppendFixed64Arr(nil, pkt, 11); !slices.Equal(got, []uint64{111, 222}) {
		t.Fatalf("AppendFixed64Arr = %v", got)
	}
	if got := AppendSfixed32Arr(nil, pkt, 12); !slices.Equal(got, []int32{-11, 22}) {
		t.Fatalf("AppendSfixed32Arr = %v", got)
	}
	if got := AppendSfixed64Arr(nil, pkt, 13); !slices.Equal(got, []int64{-111, 222}) {
		t.Fatalf("AppendSfixed64Arr = %v", got)
	}

	// CountedArrLen for string, bytes, and numeric types
	if n := CountedArrLen(pkt, 1, WireString); n != len(strs) {
		t.Fatalf("CountedArrLen(string) = %d, want %d", n, len(strs))
	}
	if n := CountedArrLen(pkt, 6, WireBytes); n != 2 {
		t.Fatalf("CountedArrLen(bytes) = %d, want 2", n)
	}
	if n := CountedArrLen(pkt, 2, WireUint); n != len(u32s) {
		t.Fatalf("CountedArrLen(uint) = %d, want %d", n, len(u32s))
	}
	if n := CountedArrLen(pkt, 1, WireUint); n != 0 {
		t.Fatalf("CountedArrLen(wrong elem) = %d, want 0", n)
	}
	if n := CountedArrLen(pkt, 99, WireString); n != 0 {
		t.Fatalf("CountedArrLen(missing) = %d, want 0", n)
	}

	// Malformed packet paths for CountedArrLen and Read*Arr
	badPkt := []byte{0x00} // truncated tag
	if n := CountedArrLen(badPkt, 1, WireString); n != 0 {
		t.Fatalf("CountedArrLen(bad) = %d, want 0", n)
	}
	if _, ok := ReadStringArr(badPkt, 1); ok {
		t.Fatalf("ReadStringArr(bad) expected false")
	}

	// Invalid UTF-8 in WireString array
	var badUTF8 Encoder
	badUTF8.writeTag(1, WireArray)
	badBody := []byte{WireString, (1 << 1) | 1, (2 << 1) | 1, 0xff, 0xfe}
	badUTF8.WriteRaw(AppendVarint(nil, uint64(len(badBody))))
	badUTF8.WriteRaw(badBody)
	if n := CountedArrLen(badUTF8.Finish(), 1, WireString); n != 0 {
		t.Fatalf("CountedArrLen(bad utf8) = %d, want 0", n)
	}
	if _, ok := ReadStringArr(badUTF8.Finish(), 1); ok {
		t.Fatalf("ReadStringArr(bad utf8) expected false")
	}
}

func TestWireMapHelpers(t *testing.T) {
	if !IsValidMapKeyWireType(WireString) || IsValidMapKeyWireType(WireFloat32) {
		t.Fatalf("IsValidMapKeyWireType unexpected result")
	}
	if !IsValidMapValWireType(WireUint) || IsValidMapValWireType(WireBoolTrue) {
		t.Fatalf("IsValidMapValWireType unexpected result")
	}

	m := map[string]uint64{
		"beta":  2,
		"alpha": 1,
		"gamma": 3,
		"delta": 4,
	}
	var e Encoder
	e.WriteMapStringUintDeterministic(1, m)
	e.WriteMapStringUint(2, m)
	pkt := e.Finish()

	got, ok := ReadMapStringUint(pkt, 1, false)
	if !ok || len(got) != len(m) || got["alpha"] != 1 || got["gamma"] != 3 {
		t.Fatalf("ReadMapStringUint = (%v, %v)", got, ok)
	}
	gotZC, ok := ReadMapStringUint(pkt, 2, true)
	if !ok || len(gotZC) != len(m) {
		t.Fatalf("ReadMapStringUint(zc) = (%v, %v)", gotZC, ok)
	}
	if v, ok := LookupMapStringUint(pkt, 1, "gamma"); !ok || v != 3 {
		t.Fatalf("LookupMapStringUint(gamma) = (%d, %v)", v, ok)
	}
	if _, ok := LookupMapStringUint(pkt, 1, "missing"); ok {
		t.Fatalf("LookupMapStringUint(missing) expected false")
	}

	// Deterministic with >16 keys to exercise slices.Sort branch
	bigMap := make(map[string]uint64, 20)
	for i := range 20 {
		bigMap[string(rune('a'+i))+"_key"] = uint64(i)
	}
	encBig := EncodeMapStringUint(nil, bigMap, true)
	if len(encBig) == 0 {
		t.Fatalf("EncodeMapStringUint returned empty")
	}

	// ParseMapHeader malformed
	if _, _, _, _, ok := ParseMapHeader([]byte{WireString}); ok {
		t.Fatalf("ParseMapHeader(short) expected false")
	}
	if _, _, _, _, ok := ParseMapHeader([]byte{WireFloat32, WireUint, 1}); ok {
		t.Fatalf("ParseMapHeader(bad key) expected false")
	}
}

func TestCopyPacket(t *testing.T) {
	raw := []byte{1, 2, 3, 4}
	// Non-overlapping
	out := CopyPacket([]byte{0}, raw)
	if !bytes.Equal(out, []byte{0, 1, 2, 3, 4}) {
		t.Fatalf("CopyPacket(non-overlap) = %v", out)
	}
	// Overlapping backing array
	buf := make([]byte, 2, 8)
	buf[0], buf[1] = 10, 20
	sub := buf[1:2]
	out2 := CopyPacket(buf[:1], sub)
	if !bytes.Equal(out2, []byte{10, 20}) {
		t.Fatalf("CopyPacket(overlap) = %v", out2)
	}
}

func TestScalarWriteAndRead(t *testing.T) {
	var e Encoder
	e.WriteUint(1, 12345)
	e.WriteInt(2, -9876)
	e.WriteBool(3, true)
	e.WriteBool(4, false)
	e.WriteFixed32(5, 0xdeadbeef)
	e.WriteSfixed32(6, -123456)
	e.WriteFloat32(7, 3.5)
	e.WriteFixed64(8, 0x0102030405060708)
	e.WriteSfixed64(9, -1234567890123)
	e.WriteFloat64(10, -2.25)
	e.WriteString(11, "hello world")
	e.WriteString(12, string(bytes.Repeat([]byte("z"), 200))) // >63 bytes varint path
	e.WriteBytes(13, []byte{0x01, 0x02, 0x03})
	pkt := e.Finish()

	if err := ValidatePacket(pkt); err != nil {
		t.Fatalf("ValidatePacket returned error: %v", err)
	}
	if v, ok := ReadUint(pkt, 1); !ok || v != 12345 {
		t.Fatalf("ReadUint = (%d, %v)", v, ok)
	}
	if v, ok := ReadInt(pkt, 2); !ok || v != -9876 {
		t.Fatalf("ReadInt = (%d, %v)", v, ok)
	}
	if v, ok := ReadBool(pkt, 3); !ok || !v {
		t.Fatalf("ReadBool(true) = (%v, %v)", v, ok)
	}
	if v, ok := ReadBool(pkt, 4); !ok || v {
		t.Fatalf("ReadBool(false) = (%v, %v)", v, ok)
	}
	if v, ok := ReadFixed32(pkt, 5); !ok || v != 0xdeadbeef {
		t.Fatalf("ReadFixed32 = (%x, %v)", v, ok)
	}
	if v, ok := ReadSfixed32(pkt, 6); !ok || v != -123456 {
		t.Fatalf("ReadSfixed32 = (%d, %v)", v, ok)
	}
	if v, ok := ReadFloat32(pkt, 7); !ok || v != 3.5 {
		t.Fatalf("ReadFloat32 = (%v, %v)", v, ok)
	}
	if v, ok := ReadFixed64(pkt, 8); !ok || v != 0x0102030405060708 {
		t.Fatalf("ReadFixed64 = (%x, %v)", v, ok)
	}
	if v, ok := ReadSfixed64(pkt, 9); !ok || v != -1234567890123 {
		t.Fatalf("ReadSfixed64 = (%d, %v)", v, ok)
	}
	if v, ok := ReadFloat64(pkt, 10); !ok || v != -2.25 {
		t.Fatalf("ReadFloat64 = (%v, %v)", v, ok)
	}
	if v, ok := ReadString(pkt, 11); !ok || v != "hello world" {
		t.Fatalf("ReadString = (%q, %v)", v, ok)
	}
	if v, ok := ReadStringZeroCopy(pkt, 12); !ok || len(v) != 200 {
		t.Fatalf("ReadStringZeroCopy(long) = (len=%d, %v)", len(v), ok)
	}
	if v, ok := ReadStringBytes(pkt, 11); !ok || string(v) != "hello world" {
		t.Fatalf("ReadStringBytes = (%q, %v)", v, ok)
	}
	if v, ok := ReadBytes(pkt, 13); !ok || !bytes.Equal(v, []byte{1, 2, 3}) {
		t.Fatalf("ReadBytes = (%x, %v)", v, ok)
	}
	if _, _, ok := LocateField(pkt, 11); !ok {
		t.Fatalf("LocateField(11) expected true")
	}
	if _, _, ok := LocateField(pkt, 99); ok {
		t.Fatalf("LocateField(99) expected false")
	}

	// Encoder.Reset
	e.Reset()
	if len(e.Finish()) != 0 {
		t.Fatalf("Reset did not clear buffer")
	}
}

func TestSubMsgAndSubMsgArr(t *testing.T) {
	var e Encoder
	e.BeginSubMsg(1)
	e.WriteString(1, "seattle")
	e.EndSubMsg()

	// Second occurrence of field 1 to exercise mergeSubMsgSegments & ReadNestedStringBytes merge
	e.BeginSubMsg(1)
	e.WriteString(1, "portland")
	e.WriteUint(2, 42)
	e.EndSubMsg()

	// Repeated sub-message array
	e.BeginSubMsgArr(2)
	e.BeginSubMsgElem()
	e.WriteString(1, "elem0")
	e.EndSubMsgElem()
	e.BeginSubMsgElem()
	e.WriteString(1, "elem1")
	e.EndSubMsgElem()
	e.EndSubMsgArr()

	pkt := e.Finish()

	sub, ok := ReadSubMsg(pkt, 1)
	if !ok {
		t.Fatalf("ReadSubMsg failed")
	}
	if s, ok := ReadString(sub, 1); !ok || s != "portland" {
		t.Fatalf("merged submsg field 1 = (%q, %v), want portland", s, ok)
	}
	if s, ok := ReadNestedString(pkt, 1, 1); !ok || s != "portland" {
		t.Fatalf("ReadNestedString = (%q, %v)", s, ok)
	}
	if s, ok := ReadNestedStringZeroCopy(pkt, 1, 1); !ok || s != "portland" {
		t.Fatalf("ReadNestedStringZeroCopy = (%q, %v)", s, ok)
	}

	if n := SubMsgArrLen(pkt, 2); n != 2 {
		t.Fatalf("SubMsgArrLen = %d, want 2", n)
	}
	if s, ok := ReadArrNestedString(pkt, 2, 0, 1); !ok || s != "elem0" {
		t.Fatalf("ReadArrNestedString(0) = (%q, %v)", s, ok)
	}
	if s, ok := ReadArrNestedStringZeroCopy(pkt, 2, 1, 1); !ok || s != "elem1" {
		t.Fatalf("ReadArrNestedStringZeroCopy(1) = (%q, %v)", s, ok)
	}

	var seen []string
	IterSubMsgArr(pkt, 2, func(i int, elem []byte) bool {
		if s, ok := ReadString(elem, 1); ok {
			seen = append(seen, s)
		}
		return true
	})
	if !slices.Equal(seen, []string{"elem0", "elem1"}) {
		t.Fatalf("IterSubMsgArr = %v", seen)
	}
}

func TestWireLowLevelHelpers(t *testing.T) {
	// ReadVarintAt
	for _, want := range []uint64{7, 300, 1 << 20, 1 << 50} {
		buf := AppendVarint(nil, want)
		if v, next := ReadVarintAt(buf, 0); v != want || next != len(buf) {
			t.Fatalf("ReadVarintAt(%d) = (%d, %d)", want, v, next)
		}
	}

	// PutOverlong2BVarint
	var tmp [2]byte
	PutOverlong2BVarint(tmp[:], 42)
	if v, n := DecodeVarint(tmp[:]); n != 2 || v != 42 {
		t.Fatalf("PutOverlong2BVarint decoded (%d, %d)", v, n)
	}

	// BackpatchContainerLen4 (normal and >16KB)
	small := append([]byte{0, 0, 0, 0}, []byte("hello")...)
	small = BackpatchContainerLen4(small, 0)
	if v, n := DecodeVarint(small); n == 0 || int(v) != len(small)-n || string(small[n:]) != "hello" {
		t.Fatalf("BackpatchContainerLen4(small) failed")
	}

	// WriteField0Fields & WriteField0Schema
	var e Encoder
	e.WriteField0Fields(map[uint32]string{1: "a", 2: "b"})
	if err := ValidatePacket(e.Finish()); err != nil {
		t.Fatalf("WriteField0Fields produced invalid packet: %v", err)
	}
	e.Reset()
	e.WriteField0Schema([]string{"id", "", "name"})
	if err := ValidatePacket(e.Finish()); err != nil {
		t.Fatalf("WriteField0Schema produced invalid packet: %v", err)
	}
}

func TestValidateAllWireTypesAndDeepNesting(t *testing.T) {
	var e Encoder
	e.WriteUint(1, 1)
	e.WriteInt(2, -2)
	e.WriteBool(3, true)
	e.WriteBool(4, false)
	e.WriteFixed32(5, 5)
	e.WriteFixed64(6, 6)
	e.WriteSfixed32(7, -7)
	e.WriteSfixed64(8, -8)
	e.WriteFloat32(9, 9.5)
	e.WriteFloat64(10, 10.5)
	e.WriteString(11, "eleven")
	e.WriteBytes(12, []byte{12})
	e.WriteStringArr(13, []string{"a", "b"})
	e.WriteUint32Arr(14, []uint32{1, 2})
	e.WriteSintArr(15, []int64{-1, 1})
	e.WriteFloat32Arr(16, []float32{1.0})
	e.WriteFloat64Arr(17, []float64{2.0})
	e.WriteMapStringUint(18, map[string]uint64{"k": 1})

	// Deep nesting (>8 levels) to exercise pushStack
	for i := 0; i < 12; i++ {
		e.BeginSubMsg(19)
	}
	e.WriteUint(1, 99)
	for i := 0; i < 12; i++ {
		e.EndSubMsg()
	}

	// Large submsg (>16KB) to exercise skipLargeContainer
	e.BeginSubMsg(20)
	e.WriteBytes(1, bytes.Repeat([]byte("a"), 17000))
	e.EndSubMsg()

	pkt := e.Finish()
	if err := ValidatePacket(pkt); err != nil {
		t.Fatalf("ValidatePacket failed: %v", err)
	}
	if _, _, ok := LocateField(pkt, 20); !ok {
		t.Fatalf("LocateField(20) failed")
	}

	// Large BackpatchContainerLen4 (>16KB) to exercise backpatchHugeContainerLen4
	huge := make([]byte, 4+20000)
	huge = BackpatchContainerLen4(huge, 0)
	if v, n := DecodeVarint(huge); n == 0 || int(v) != 20000 {
		t.Fatalf("BackpatchContainerLen4(huge) = (%d, %d)", v, n)
	}
}

func TestSkipValuePatchAndDeepStack(t *testing.T) {
	// Nest 40 submsgs to exceed lenStack and exercise pushStack (also exceeds MaxNestingDepth=32)
	var e Encoder
	for range 40 {
		e.BeginSubMsg(1)
	}
	e.WriteUint(1, 7)
	for range 40 {
		e.EndSubMsg()
	}
	if err := ValidatePacket(e.Finish()); err == nil {
		t.Fatalf("expected MaxNestingDepth error for 40 nested submsgs")
	}

	// PatchReservedVarint across 1B, 2B, 4B, 9B sizes
	for _, val := range []uint64{10, 300, 1 << 20, 1 << 40} {
		buf := []byte{0xaa, 0, 0xbb}
		buf = PatchReservedVarint(buf, 1, val)
		got, n := DecodeVarint(buf[1:])
		if n == 0 || got != val || buf[0] != 0xaa || buf[1+n] != 0xbb {
			t.Fatalf("PatchReservedVarint(%d) failed: got=%d n=%d", val, got, n)
		}
	}

	// SkipValue on every wire type
	var all Encoder
	all.WriteUint(1, 1)
	all.WriteInt(2, -1)
	all.WriteBool(3, true)
	all.WriteBool(4, false)
	all.WriteFixed32(5, 1)
	all.WriteFixed64(6, 1)
	all.WriteSfixed32(7, -1)
	all.WriteSfixed64(8, -1)
	all.WriteFloat32(9, 1.0)
	all.WriteFloat64(10, 1.0)
	all.WriteString(11, "s")
	all.WriteBytes(12, []byte{1})
	all.BeginSubMsg(13)
	all.WriteUint(1, 2)
	all.EndSubMsg()
	all.WriteUint32Arr(14, []uint32{1, 2})
	all.WriteMapStringUint(15, map[string]uint64{"a": 1})
	pkt := all.Finish()

	pos := 0
	for pos < len(pkt) {
		tag, tn := DecodeVarint(pkt[pos:])
		if tn == 0 {
			t.Fatalf("DecodeVarint tag failed at %d", pos)
		}
		pos += tn
		next, err := SkipValue(pkt, pos, uint8(tag&0x0F))
		if err != nil {
			t.Fatalf("SkipValue(wt=%d) failed: %v", tag&0x0F, err)
		}
		pos = next
	}

	// TrySpliceFields / TrySpliceFieldsErr
	spliced, err := TrySpliceFields(nil, pkt, 1<<1, 15, func(dst []byte, fnum uint16) []byte {
		var tmp Encoder
		tmp.WriteUint(fnum, 999)
		return append(dst, tmp.Finish()...)
	})
	if err != nil {
		t.Fatalf("TrySpliceFields failed: %v", err)
	}
	if v, ok := ReadUint(spliced, 1); !ok || v != 999 {
		t.Fatalf("spliced field 1 = (%d, %v), want 999", v, ok)
	}
	if _, err := TrySpliceFieldsErr(nil, []byte{0x00}, 0, 15, nil); err == nil {
		t.Fatalf("TrySpliceFieldsErr(corrupt) expected error")
	}
}

func TestWireMalformedErrorPaths(t *testing.T) {
	badPackets := [][]byte{
		{0x00},                              // truncated tag
		{0x02},                              // truncated 2B tag
		{((1<<4)|WireUint)<<1 | 1},          // truncated varint
		{((1<<4)|WireFixed32)<<1 | 1, 1, 2}, // truncated fixed32
		{((1<<4)|WireFixed64)<<1 | 1, 1, 2, 3, 4},              // truncated fixed64
		{((1<<4)|WireFloat32)<<1 | 1, 1},                       // truncated float32
		{((1<<4)|WireFloat64)<<1 | 1, 1},                       // truncated float64
		{((1<<4)|WireString)<<1 | 1, (3 << 1) | 1, 'a'},        // truncated string
		{((1<<4)|WireString)<<1 | 1, (2 << 1) | 1, 0xff, 0xfe}, // invalid UTF-8
		{((1<<4)|WireBytes)<<1 | 1, (5 << 1) | 1, 1},           // truncated bytes
		{((1<<4)|WireSubMsg)<<1 | 1, (5 << 1) | 1, 1},          // truncated submsg
		{((1<<4)|WireArray)<<1 | 1, (1 << 1) | 1, WireUint},    // short array
		{((1<<4)|WireMap)<<1 | 1, (1 << 1) | 1, WireString},    // short map
		{((1<<4)|WireExtended)<<1 | 1, (5 << 1) | 1, 1},        // truncated extended
	}
	for i, pkt := range badPackets {
		if err := ValidatePacket(pkt); err == nil {
			t.Fatalf("case %d: ValidatePacket expected error", i)
		}
		_, _ = ReadSubMsg(pkt, 1)
		_ = SubMsgArrLen(pkt, 1)
		_, _ = ReadSubMsgArrElem(pkt, 1, 0)
		IterSubMsgArr(pkt, 1, func(int, []byte) bool { return true })
		_, _ = ReadNestedString(pkt, 1, 1)
		_, _ = ReadMapStringUint(pkt, 1, false)
		_, _ = LookupMapStringUint(pkt, 1, "k")
		_, _ = TrySpliceFieldsErr(nil, pkt, 0, 10, nil)
	}

	// ReadSubMsg with 2B tag and multi-byte tag (>15 field number)
	var e Encoder
	e.BeginSubMsg(200)
	e.WriteString(1, "bigtag")
	e.EndSubMsg()
	e.BeginSubMsg(5000)
	e.WriteString(1, "hugetag")
	e.EndSubMsg()
	pkt := e.Finish()
	if sub, ok := ReadSubMsg(pkt, 200); !ok {
		t.Fatalf("ReadSubMsg(200) failed")
	} else if s, ok := ReadString(sub, 1); !ok || s != "bigtag" {
		t.Fatalf("ReadString(200) = (%q, %v)", s, ok)
	}
	if sub, ok := ReadSubMsg(pkt, 5000); !ok {
		t.Fatalf("ReadSubMsg(5000) failed")
	} else if s, ok := ReadString(sub, 1); !ok || s != "hugetag" {
		t.Fatalf("ReadString(5000) = (%q, %v)", s, ok)
	}

	// ReadElem / CountSubMsgArrElems malformed
	if _, ok := ReadElem([]byte{WireSubMsg, (1 << 1) | 1, (5 << 1) | 1, 1}, 0); ok {
		t.Fatalf("ReadElem(truncated) expected false")
	}
	if _, ok := CountSubMsgArrElems([]byte{WireSubMsg, (1 << 1) | 1, (5 << 1) | 1, 1}); ok {
		t.Fatalf("CountSubMsgArrElems(truncated) expected false")
	}
}
