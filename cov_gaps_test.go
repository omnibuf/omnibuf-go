package omnibuf

import (
	"bytes"
	"math"
	"slices"
	"testing"
	"unsafe"

	"github.com/omnibuf/omnibuf-go/wire"
)

func TestEncodeAndDecodeLenDelimArrAs(t *testing.T) {
	strs := []string{"one", "two", "three"}
	// WireString fast path + WireBytes fallback path
	encStr := encodeStringArrAs(nil, strs, wire.WireString)
	encStrAsBytes := encodeStringArrAs(nil, strs, wire.WireBytes)

	bLen, bn := wire.DecodeVarint(encStrAsBytes)
	if bn == 0 || int(bLen) != len(encStrAsBytes)-bn {
		t.Fatalf("encodeStringArrAs(WireBytes) invalid len")
	}
	decStr, ok := appendStringArrBodyAs(nil, encStrAsBytes[bn:], false, wire.WireBytes)
	if !ok || !slices.Equal(decStr, strs) {
		t.Fatalf("appendStringArrBodyAs(WireBytes) = (%v, %v)", decStr, ok)
	}
	bLen0, bn0 := wire.DecodeVarint(encStr)
	decStr0, ok := appendStringArrBodyAs(nil, encStr[bn0:bn0+int(bLen0)], true, wire.WireString)
	if !ok || !slices.Equal(decStr0, strs) {
		t.Fatalf("appendStringArrBodyAs(WireString) = (%v, %v)", decStr0, ok)
	}

	rawItems := [][]byte{[]byte("foo"), []byte("bar")}
	encBytes := encodeBytesArrAs(nil, rawItems, wire.WireBytes)
	encBytesAsStr := encodeBytesArrAs(nil, rawItems, wire.WireString)

	bl1, bn1 := wire.DecodeVarint(encBytes)
	decB1, ok := appendBytesArrBodyAs(nil, encBytes[bn1:bn1+int(bl1)], false, wire.WireBytes)
	if !ok || len(decB1) != 2 || !bytes.Equal(decB1[0], []byte("foo")) {
		t.Fatalf("appendBytesArrBodyAs(WireBytes) = (%v, %v)", decB1, ok)
	}
	bl2, bn2 := wire.DecodeVarint(encBytesAsStr)
	decB2, ok := appendBytesArrBodyAs(nil, encBytesAsStr[bn2:bn2+int(bl2)], true, wire.WireString)
	if !ok || len(decB2) != 2 || !bytes.Equal(decB2[1], []byte("bar")) {
		t.Fatalf("appendBytesArrBodyAs(WireString) = (%v, %v)", decB2, ok)
	}

	// Malformed UTF-8 in WireString via appendLenDelimArrBody
	badBody := []byte{wire.WireString, (1 << 1) | 1, (2 << 1) | 1, 0xff, 0xfe}
	if _, ok := appendBytesArrBodyAs(nil, badBody, false, wire.WireString); ok {
		t.Fatalf("expected UTF-8 failure")
	}
}

func TestField0AppendAndValidate(t *testing.T) {
	meta := &SchemaMeta{
		TypeName: "example.User",
		Fields: map[uint32]string{
			1: "id",
			2: "name",
		},
		Children: map[uint32]*SchemaMeta{
			3: {
				TypeName: "example.Address",
				Fields:   map[uint32]string{1: "city"},
			},
		},
	}

	pkt := meta.AppendField0(nil, true)
	if len(pkt) == 0 || pkt[0] != 0x19 {
		t.Fatalf("AppendField0 unexpected prefix: %x", pkt)
	}

	next, err := ValidateField0(pkt, 1, 0)
	if err != nil || next != len(pkt) {
		t.Fatalf("ValidateField0 = (%d, %v), want (%d, nil)", next, err, len(pkt))
	}

	next2, err := ValidateField0WithMaxDepth(pkt, 1, 0, 8)
	if err != nil || next2 != len(pkt) {
		t.Fatalf("ValidateField0WithMaxDepth = (%d, %v)", next2, err)
	}

	next3, err := validateField0(pkt, 1, wire.WireSubMsg, 0)
	if err != nil || next3 != len(pkt) {
		t.Fatalf("validateField0 = (%d, %v)", next3, err)
	}

	// Error paths
	if _, err := ValidateField0WithMaxDepth(pkt, -1, 0, 0); err == nil {
		t.Fatalf("expected out-of-bounds error")
	}
	if _, err := ValidateField0WithMaxDepth(pkt, 1, 0, 1); err == nil {
		t.Fatalf("expected max depth error")
	}
	if _, err := validateField0(pkt, 1, wire.WireUint, 0); err == nil {
		t.Fatalf("expected invalid wire type error")
	}
}

func TestDecodeMapBodyBlindAndAppendBlindSlices(t *testing.T) {
	enc := wire.EncodeMapStringUint(nil, map[string]uint64{"a": 1, "b": 2}, true)
	bLen, bn := wire.DecodeVarint(enc)
	m, err := decodeMapBodyBlind(enc[bn:bn+int(bLen)], nil, 0)
	if err != nil || m["a"] != uint64(1) || m["b"] != uint64(2) {
		t.Fatalf("decodeMapBodyBlind = (%v, %v)", m, err)
	}
	if _, err := decodeMapBodyBlind(enc[bn:bn+int(bLen)], nil, MaxNestingDepth+1); err == nil {
		t.Fatalf("expected depth error")
	}
	if _, err := decodeMapBodyBlind([]byte{wire.WireString}, nil, 0); err == nil {
		t.Fatalf("expected invalid map error")
	}

	// appendBlindSlices happy paths + mismatch
	if got, err := appendBlindSlices([]uint64{1}, []uint64{2}); err != nil || !slices.Equal(got.([]uint64), []uint64{1, 2}) {
		t.Fatalf("appendBlindSlices(uint64) = (%v, %v)", got, err)
	}
	if got, err := appendBlindSlices([]int64{-1}, []int64{2}); err != nil || !slices.Equal(got.([]int64), []int64{-1, 2}) {
		t.Fatalf("appendBlindSlices(int64) = (%v, %v)", got, err)
	}
	if got, err := appendBlindSlices([]bool{true}, []bool{false}); err != nil || !slices.Equal(got.([]bool), []bool{true, false}) {
		t.Fatalf("appendBlindSlices(bool) = (%v, %v)", got, err)
	}
	if got, err := appendBlindSlices([]string{"a"}, []string{"b"}); err != nil || !slices.Equal(got.([]string), []string{"a", "b"}) {
		t.Fatalf("appendBlindSlices(string) = (%v, %v)", got, err)
	}
	if _, err := appendBlindSlices([]uint64{1}, []string{"bad"}); err == nil {
		t.Fatalf("expected type mismatch error")
	}
}

func TestSkipLargeContainerAndValidateContainerEntry(t *testing.T) {
	// Container >16KB
	payload := bytes.Repeat([]byte("a"), 20000)
	pkt := wire.AppendVarint(nil, uint64(len(payload)))
	pkt = append(pkt, payload...)

	next, ok := skipLargeContainer(pkt, 0)
	if !ok || next != len(pkt) {
		t.Fatalf("skipLargeContainer = (%d, %v), want (%d, true)", next, ok, len(pkt))
	}
	if _, ok := skipLargeContainer(pkt[:len(pkt)-1], 0); ok {
		t.Fatalf("skipLargeContainer(truncated) expected false")
	}

	// validateContainerEntryChecked
	nextBool, err := validateContainerEntryChecked([]byte{1}, 0, wire.WireBoolFalse, 0, true)
	if err != nil || nextBool != 1 {
		t.Fatalf("validateContainerEntryChecked(bool) = (%d, %v)", nextBool, err)
	}
	if _, err := validateContainerEntryChecked([]byte{2}, 0, wire.WireBoolFalse, 0, true); err == nil {
		t.Fatalf("validateContainerEntryChecked(invalid bool) expected error")
	}
}

type fakeProtoStruct struct {
	ID            uint64 `protobuf:"varint,1,opt,name=id,proto3"`
	sizeCache     int32
	unknownFields []byte
}

func TestInspectProtoState(t *testing.T) {
	off := InspectProtoState[fakeProtoStruct]()
	if off.sizeCacheOff == noFieldOffset || off.unknownFieldsOff == noFieldOffset {
		t.Fatalf("InspectProtoState[fakeProtoStruct] did not find offsets: %+v", off)
	}
	plain := InspectProtoState[int]()
	if plain.sizeCacheOff != noFieldOffset || plain.unknownFieldsOff != noFieldOffset {
		t.Fatalf("InspectProtoState[int] expected noFieldOffset: %+v", plain)
	}
}

func TestDecodeBlindAllArrayAndMapTypes(t *testing.T) {
	var e wire.Encoder
	// Scalar + float NaN/Inf check later
	e.WriteUint(1, 42)
	e.WriteInt(2, -7)
	e.WriteBool(3, true)
	e.WriteFixed32(4, 100)
	e.WriteFixed64(5, 200)
	e.WriteSfixed32(6, -100)
	e.WriteSfixed64(7, -200)
	e.WriteFloat32(8, 1.5)
	e.WriteFloat64(9, 2.5)
	e.WriteString(10, "hi")
	e.WriteBytes(11, []byte{1, 2})

	// All array element types to exercise decodeArrayBlind
	e.WriteUint32Arr(12, []uint32{1, 2})
	e.WriteSintArr(13, []int64{-1, 2})
	e.WriteStringArr(14, []string{"a", "b"})
	e.WriteFloat32Arr(15, []float32{1.5, 2.5})
	e.WriteFloat64Arr(16, []float64{3.5, 4.5})

	// Remaining array element types via raw wire
	writeArr := func(f uint16, enc []byte) {
		e.WriteRaw(wire.AppendVarint(nil, (uint64(f)<<4)|uint64(wire.WireArray)))
		e.WriteRaw(enc)
	}
	writeArr(17, wire.EncodeBoolArr(nil, []bool{true, false}))
	writeArr(18, wire.EncodeBytesArr(nil, [][]byte{[]byte("x"), []byte("y")}))
	writeArr(19, wire.EncodeFixed32Arr(nil, []uint32{10, 20}, wire.WireFixed32))
	writeArr(20, wire.EncodeFixed64Arr(nil, []uint64{100, 200}, wire.WireFixed64))
	writeArr(21, wire.EncodeFixed32Arr(nil, []int32{-10, 20}, wire.WireSfixed32))
	writeArr(22, wire.EncodeFixed64Arr(nil, []int64{-100, 200}, wire.WireSfixed64))

	// Repeated sub-message array
	e.BeginSubMsgArr(23)
	e.BeginSubMsgElem()
	e.WriteUint(1, 99)
	e.EndSubMsgElem()
	e.EndSubMsgArr()

	// Maps with various key/val wire types to exercise decodeMapKeyBlind & decodeMapValBlind
	writeMap := func(f uint16, keyWT, valWT uint8, count uint64, pairs []byte) {
		body := []byte{keyWT, valWT}
		body = wire.AppendVarint(body, count)
		body = append(body, pairs...)
		e.WriteRaw(wire.AppendVarint(nil, (uint64(f)<<4)|uint64(wire.WireMap)))
		e.WriteRaw(wire.AppendVarint(nil, uint64(len(body))))
		e.WriteRaw(body)
	}
	// uint -> sint
	var p1 []byte
	p1 = wire.AppendVarint(p1, 1)
	p1 = wire.AppendVarint(p1, wire.EncodeZigZag(-5))
	writeMap(24, wire.WireUint, wire.WireSint, 1, p1)
	// sint -> bool
	var p2 []byte
	p2 = wire.AppendVarint(p2, wire.EncodeZigZag(-2))
	p2 = append(p2, 1)
	writeMap(25, wire.WireSint, wire.WireBoolFalse, 1, p2)
	// bool -> fixed32
	var p3 []byte
	p3 = append(p3, 1, 1, 0, 0, 0)
	writeMap(26, wire.WireBoolFalse, wire.WireFixed32, 1, p3)
	// fixed32 -> fixed64
	var p4 []byte
	p4 = append(p4, 2, 0, 0, 0, 3, 0, 0, 0, 0, 0, 0, 0)
	writeMap(27, wire.WireFixed32, wire.WireFixed64, 1, p4)
	// fixed64 -> sfixed32
	var p5 []byte
	p5 = append(p5, 4, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff)
	writeMap(28, wire.WireFixed64, wire.WireSfixed32, 1, p5)
	// sfixed32 -> sfixed64
	var p6 []byte
	p6 = append(p6, 0xfe, 0xff, 0xff, 0xff, 0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)
	writeMap(29, wire.WireSfixed32, wire.WireSfixed64, 1, p6)
	// sfixed64 -> float32
	var p7 []byte
	p7 = append(p7, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x80, 0x3f)
	writeMap(30, wire.WireSfixed64, wire.WireFloat32, 1, p7)
	// string -> float64
	var p8 []byte
	p8 = wire.AppendVarint(p8, 1)
	p8 = append(p8, 'k', 0, 0, 0, 0, 0, 0, 0xf0, 0x3f)
	writeMap(31, wire.WireString, wire.WireFloat64, 1, p8)
	// string -> bytes
	var p9 []byte
	p9 = wire.AppendVarint(p9, 1)
	p9 = append(p9, 'b')
	p9 = wire.AppendVarint(p9, 2)
	p9 = append(p9, 0xaa, 0xbb)
	writeMap(32, wire.WireString, wire.WireBytes, 1, p9)
	// string -> string
	var p10 []byte
	p10 = wire.AppendVarint(p10, 1)
	p10 = append(p10, 's')
	p10 = wire.AppendVarint(p10, 1)
	p10 = append(p10, 'v')
	writeMap(33, wire.WireString, wire.WireString, 1, p10)

	pkt := e.Finish()
	// Concatenate pkt with itself to exercise appendBlindSlices across all slice types!
	merged := append(append([]byte(nil), pkt...), pkt...)

	got, err := DecodeBlind(merged)
	if err != nil {
		t.Fatalf("DecodeBlind failed: %v", err)
	}
	if len(got) < 30 {
		t.Fatalf("DecodeBlind returned only %d fields", len(got))
	}
	if _, err := DecodeBlindJSON(pkt); err != nil {
		t.Fatalf("DecodeBlindJSON failed: %v", err)
	}
	if err := validateMessageBytes(pkt, 0); err != nil {
		t.Fatalf("validateMessageBytes failed: %v", err)
	}
}

func TestMarshalAppendProtoResetAndBlindEdges(t *testing.T) {
	type sample struct {
		ID   uint64 `omnibuf:"1"`
		Name string `omnibuf:"2"`
	}
	out, err := MarshalAppend([]byte("hdr"), &sample{ID: 7, Name: "ok"})
	if err != nil || !bytes.HasPrefix(out, []byte("hdr")) {
		t.Fatalf("MarshalAppend = (%x, %v)", out, err)
	}

	// ProtoStateOffsets.Reset
	s := fakeProtoStruct{ID: 1, sizeCache: 42, unknownFields: []byte{1, 2}}
	off := InspectProtoState[fakeProtoStruct]()
	off.Reset(unsafe.Pointer(&s), true)
	if s.sizeCache != 0 || len(s.unknownFields) != 2 {
		t.Fatalf("Reset(merge=true) unexpected: %+v", s)
	}
	s.sizeCache = 99
	off.Reset(unsafe.Pointer(&s), false)
	if s.sizeCache != 0 || s.unknownFields != nil {
		t.Fatalf("Reset(merge=false) unexpected: %+v", s)
	}

	// pbTagEncToWireOpt
	for _, enc := range []string{"varint", "zigzag32", "zigzag64", "fixed32", "fixed64", "bytes", "group", "other"} {
		_ = pbTagEncToWireOpt(enc)
	}

	// DecodeBlindJSON with NaN / Inf in scalar and array
	var e wire.Encoder
	e.WriteFloat32(1, float32(math.NaN()))
	if _, err := DecodeBlindJSON(e.Finish()); err == nil {
		t.Fatalf("expected ErrNonFiniteFloat for float32 NaN")
	}
	e.Reset()
	e.WriteFloat64Arr(1, []float64{1.0, math.Inf(1)})
	if _, err := DecodeBlindJSON(e.Finish()); err == nil {
		t.Fatalf("expected ErrNonFiniteFloat for float64 array Inf")
	}

	// mergeSchemaMeta via two concatenated packets with Field #0
	m1 := &SchemaMeta{
		TypeName: "pkg.Msg",
		Fields:   map[uint32]string{1: "a"},
		Children: map[uint32]*SchemaMeta{2: {TypeName: "pkg.Sub", Fields: map[uint32]string{1: "x"}}},
	}
	m2 := &SchemaMeta{
		TypeName: "pkg.Msg",
		Fields:   map[uint32]string{3: "b"},
		Children: map[uint32]*SchemaMeta{2: {TypeName: "pkg.Sub", Fields: map[uint32]string{2: "y"}}},
	}
	var p1, p2 wire.Encoder
	p1.WriteRaw(m1.AppendField0(nil, true))
	p1.WriteUint(1, 10)
	p2.WriteRaw(m2.AppendField0(nil, true))
	p2.WriteUint(3, 20)
	merged := append(p1.Finish(), p2.Finish()...)
	got, err := DecodeBlind(merged)
	if err != nil || got["a"] != uint64(10) || got["b"] != uint64(20) {
		t.Fatalf("DecodeBlind(merged Field0) = (%v, %v)", got, err)
	}
}

func TestCodecTableRichStructRoundTrip(t *testing.T) {
	type inner struct {
		Tag string `omnibuf:"1"`
	}
	type rich struct {
		B       bool              `omnibuf:"1"`
		I32     int32             `omnibuf:"2"`
		I64     int64             `omnibuf:"3"`
		U32     uint32            `omnibuf:"4"`
		U64     uint64            `omnibuf:"5"`
		F32     float32           `omnibuf:"6"`
		F64     float64           `omnibuf:"7"`
		S       string            `omnibuf:"8"`
		Raw     []byte            `omnibuf:"9"`
		Fix32   uint32            `omnibuf:"10,wire=fixed32"`
		Fix64   uint64            `omnibuf:"11,wire=fixed64"`
		Sfix32  int32             `omnibuf:"12,wire=sfixed32"`
		Sfix64  int64             `omnibuf:"13,wire=sfixed64"`
		Bools   []bool            `omnibuf:"14"`
		I32s    []int32           `omnibuf:"15"`
		I64s    []int64           `omnibuf:"16"`
		U32s    []uint32          `omnibuf:"17"`
		U64s    []uint64          `omnibuf:"18"`
		F32s    []float32         `omnibuf:"19"`
		F64s    []float64         `omnibuf:"20"`
		Strs    []string          `omnibuf:"21"`
		BytesA  [][]byte          `omnibuf:"22"`
		Sub     *inner            `omnibuf:"23"`
		Subs    []*inner          `omnibuf:"24"`
		MInt    map[int32]string  `omnibuf:"25"`
		MUint   map[uint64]bool   `omnibuf:"26"`
		MBool   map[bool]int64    `omnibuf:"27"`
		MBytes  map[string][]byte `omnibuf:"28"`
		MSub    map[string]*inner `omnibuf:"29"`
		Fix32s  []uint32          `omnibuf:"30,wire=fixed32"`
		Fix64s  []uint64          `omnibuf:"31,wire=fixed64"`
		Sfix32s []int32           `omnibuf:"32,wire=sfixed32"`
		Sfix64s []int64           `omnibuf:"33,wire=sfixed64"`
	}

	in := rich{
		B:       true,
		I32:     -32,
		I64:     -64,
		U32:     32,
		U64:     64,
		F32:     1.5,
		F64:     2.5,
		S:       "hello",
		Raw:     []byte{1, 2, 3},
		Fix32:   100,
		Fix64:   200,
		Sfix32:  -100,
		Sfix64:  -200,
		Bools:   []bool{true, false},
		I32s:    []int32{-1, 1},
		I64s:    []int64{-2, 2},
		U32s:    []uint32{1, 2},
		U64s:    []uint64{3, 4},
		F32s:    []float32{1.25},
		F64s:    []float64{2.25},
		Strs:    []string{"a", "b"},
		BytesA:  [][]byte{[]byte("x"), []byte("y")},
		Sub:     &inner{Tag: "sub"},
		Subs:    []*inner{{Tag: "s1"}, {Tag: "s2"}},
		MInt:    map[int32]string{-1: "neg", 1: "pos"},
		MUint:   map[uint64]bool{1: true, 2: false},
		MBool:   map[bool]int64{true: 10, false: -10},
		MBytes:  map[string][]byte{"k": {9, 8}},
		MSub:    map[string]*inner{"m": {Tag: "msub"}},
		Fix32s:  []uint32{11, 22},
		Fix64s:  []uint64{33, 44},
		Sfix32s: []int32{-11, 22},
		Sfix64s: []int64{-33, 44},
	}

	opts := MarshalOptions{SelfDescribing: true, Deterministic: true}
	pkt, err := opts.Marshal(&in)
	if err != nil {
		t.Fatalf("opts.Marshal failed: %v", err)
	}

	var out rich
	if err := Unmarshal(pkt, &out); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if out.S != in.S || out.Sub == nil || out.Sub.Tag != "sub" || len(out.Subs) != 2 || out.MInt[-1] != "neg" || out.MSub["m"].Tag != "msub" {
		t.Fatalf("roundtrip mismatch: %+v", out)
	}

	var outZC rich
	if err := (UnmarshalOptions{ZeroCopy: true}).Unmarshal(pkt, &outZC); err != nil {
		t.Fatalf("Unmarshal(ZeroCopy) failed: %v", err)
	}
	if outZC.S != in.S || len(outZC.BytesA) != 2 {
		t.Fatalf("ZeroCopy mismatch: %+v", outZC)
	}
}

func TestCodecTableMergeAndValueTypes(t *testing.T) {
	type leaf struct {
		A uint64 `omnibuf:"1"`
		B string `omnibuf:"2"`
	}
	type msg struct {
		ValSub  leaf               `omnibuf:"1"`
		ValSubs []leaf             `omnibuf:"2"`
		M1      map[string]string  `omnibuf:"3"`
		M2      map[string]int32   `omnibuf:"4"`
		M3      map[string]uint32  `omnibuf:"5"`
		M4      map[string]float32 `omnibuf:"6"`
		M5      map[string]float64 `omnibuf:"7"`
		M6      map[int64]int64    `omnibuf:"8"`
		M7      map[uint32]uint32  `omnibuf:"9"`
		M8      map[string]leaf    `omnibuf:"10"`
		PtrU64  *uint64            `omnibuf:"11"`
		PtrStr  *string            `omnibuf:"12"`
		PtrBool *bool              `omnibuf:"13"`
		PtrF32  *float32           `omnibuf:"14"`
		PtrF64  *float64           `omnibuf:"15"`
		PtrI32  *int32             `omnibuf:"16"`
		PtrI64  *int64             `omnibuf:"17"`
		PtrU32  *uint32            `omnibuf:"18"`
	}

	u64 := uint64(42)
	str := "ptr"
	b := true
	f32 := float32(1.5)
	f64 := float64(2.5)
	i32 := int32(-3)
	i64 := int64(-4)
	u32 := uint32(5)

	in := msg{
		ValSub:  leaf{A: 1, B: "one"},
		ValSubs: []leaf{{A: 2, B: "two"}},
		M1:      map[string]string{"k": "v"},
		M2:      map[string]int32{"k": -1},
		M3:      map[string]uint32{"k": 1},
		M4:      map[string]float32{"k": 1.5},
		M5:      map[string]float64{"k": 2.5},
		M6:      map[int64]int64{-10: 10},
		M7:      map[uint32]uint32{10: 20},
		M8:      map[string]leaf{"k": {A: 9, B: "nine"}},
		PtrU64:  &u64,
		PtrStr:  &str,
		PtrBool: &b,
		PtrF32:  &f32,
		PtrF64:  &f64,
		PtrI32:  &i32,
		PtrI64:  &i64,
		PtrU32:  &u32,
	}

	pkt, err := (MarshalOptions{Deterministic: true}).Marshal(&in)
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}

	var out msg
	if err := Unmarshal(pkt, &out); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}
	if err := UnmarshalMerge(pkt, &out); err != nil {
		t.Fatalf("UnmarshalMerge failed: %v", err)
	}
	if len(out.ValSubs) != 2 || out.PtrU64 == nil || *out.PtrU64 != 42 || out.M8["k"].A != 9 {
		t.Fatalf("UnmarshalMerge mismatch: %+v", out)
	}
}

func TestMalformedBlindAndUnmarshalErrors(t *testing.T) {
	type small struct {
		A uint64 `omnibuf:"1"`
		S string `omnibuf:"2"`
	}
	badPackets := [][]byte{
		{0x00},
		{((1<<4)|wire.WireUint)<<1 | 1},
		{((1<<4)|wire.WireFixed32)<<1 | 1, 1},
		{((1<<4)|wire.WireFixed64)<<1 | 1, 1},
		{((2<<4)|wire.WireString)<<1 | 1, (2 << 1) | 1, 0xff, 0xfe},
		{((1<<4)|wire.WireArray)<<1 | 1, (2 << 1) | 1, wire.WireUint, (5 << 1) | 1},
		{((1<<4)|wire.WireMap)<<1 | 1, (3 << 1) | 1, wire.WireString, wire.WireUint, (5 << 1) | 1},
		{((1<<4)|wire.WireSubMsg)<<1 | 1, (5 << 1) | 1, 1},
	}
	for i, pkt := range badPackets {
		if _, err := DecodeBlind(pkt); err == nil {
			t.Fatalf("case %d: DecodeBlind expected error", i)
		}
		var dst small
		if err := Unmarshal(pkt, &dst); err == nil {
			t.Fatalf("case %d: Unmarshal expected error", i)
		}
	}

	// MaxBytes and MaxDepth limits
	pkt, err := Marshal(&small{A: 1, S: "hello"})
	if err != nil {
		t.Fatalf("Marshal failed: %v", err)
	}
	var dst small
	if err := (UnmarshalOptions{MaxBytes: 2}).Unmarshal(pkt, &dst); err == nil {
		t.Fatalf("expected ErrMessageTooLarge")
	}

	// ValidateValue & ValidateValueWithMaxDepth
	if _, err := ValidateValue([]byte{0x03}, 0, wire.WireUint, 0); err != nil {
		t.Fatalf("ValidateValue(uint) failed: %v", err)
	}
	if _, err := ValidateValueWithMaxDepth([]byte{0x03}, 0, wire.WireUint, 0, 0); err != nil {
		t.Fatalf("ValidateValueWithMaxDepth failed: %v", err)
	}
}
