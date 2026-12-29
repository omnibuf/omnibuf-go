package omnibufproto_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	_ "github.com/omnibuf/omnibuf-go/omnibufproto"

	"google.golang.org/protobuf/proto"

	. "github.com/omnibuf/omnibuf-go"
	"github.com/omnibuf/omnibuf-go/internal/conformance"
	"github.com/omnibuf/omnibuf-go/omnibufproto/internal/pb"
	. "github.com/omnibuf/omnibuf-go/wire"
)

// ============================================================================
// 1. Protobuf-Style TestAllTypes Schema (Covers All 12 Wire Types 0..11 + >14)
// ============================================================================

type AllTypesSubMsg struct {
	ID    uint32 `protobuf:"varint,1,opt,name=id,proto3" json:"id"`
	Label string `protobuf:"bytes,2,opt,name=label,proto3" json:"label"`
	Flag  bool   `protobuf:"varint,3,opt,name=flag,proto3" json:"flag"`
	Score int64  `protobuf:"zigzag64,4,opt,name=score,proto3" json:"score"`
}

// TestAllTypes mirrors Google Protobuf's canonical `TestAllTypesProto3` conformance
// message, exercising all 12 OmniBuf wire types (0..11) across fields 1..20.
type TestAllTypes struct {
	F1Uint32      uint32            `protobuf:"varint,1,opt,name=f1_uint32,proto3" json:"f1_uint32"`
	F2Uint64      uint64            `protobuf:"varint,2,opt,name=f2_uint64,proto3" json:"f2_uint64"`
	F3Sint32      int32             `protobuf:"zigzag32,3,opt,name=f3_sint32,proto3" json:"f3_sint32"`
	F4Sint64      int64             `protobuf:"zigzag64,4,opt,name=f4_sint64,proto3" json:"f4_sint64"`
	F5Bool        bool              `protobuf:"varint,5,opt,name=f5_bool,proto3" json:"f5_bool"`
	F6String      string            `protobuf:"bytes,6,opt,name=f6_string,proto3" json:"f6_string"`
	F7Bytes       []byte            `protobuf:"bytes,7,opt,name=f7_bytes,proto3" json:"f7_bytes"`
	F8SubMsg      *AllTypesSubMsg   `protobuf:"bytes,8,opt,name=f8_sub_msg,proto3" json:"f8_sub_msg"`
	F9StringArr   []string          `protobuf:"bytes,9,rep,name=f9_string_arr,proto3" json:"f9_string_arr"`
	F10Uint32Arr  []uint32          `protobuf:"varint,10,rep,packed,name=f10_uint32_arr,proto3" json:"f10_uint32_arr"`
	F11SubMsgArr  []AllTypesSubMsg  `protobuf:"bytes,11,rep,name=f11_sub_msg_arr,proto3" json:"f11_sub_msg_arr"`
	F12MapStrUint map[string]uint64 `protobuf:"bytes,12,rep,name=f12_map_str_uint,proto3" json:"f12_map_str_uint"`
	F13Float32    float32           `protobuf:"fixed32,13,opt,name=f13_float32,proto3" json:"f13_float32"`
	F14Float64    float64           `protobuf:"fixed64,14,opt,name=f14_float64,proto3" json:"f14_float64"`
	// Higher-numbered fields (>14) using multi-byte tags:
	F15Fixed32     uint32 `protobuf:"fixed32,15,opt,name=f15_fixed32,proto3" json:"f15_fixed32"`
	F16Fixed64     uint64 `protobuf:"fixed64,16,opt,name=f16_fixed64,proto3" json:"f16_fixed64"`
	F20OverflowStr string `protobuf:"bytes,20,opt,name=f20_overflow_str,proto3" json:"f20_overflow_str"`
}

// ConformanceVector represents a portable, language-independent test case in
// testdata/conformance_corpus.json for cross-language OmniBuf conformance testing.
type ConformanceVector struct {
	Name          string         `json:"name"`
	Category      string         `json:"category"`
	SpecSection   string         `json:"spec_section"`
	SpecApprox    bool           `json:"spec_approx,omitempty"`
	Description   string         `json:"description"`
	Schema        string         `json:"schema"`
	SkipBlind     bool           `json:"skip_blind,omitempty"`
	WireHex       string         `json:"wire_hex"`
	WireByteLen   int            `json:"wire_byte_len"`
	PresentFields []uint32       `json:"present_fields"`
	ExpectedBlind map[string]any `json:"expected_blind,omitempty"`
}

type ConformanceCorpusFile struct {
	Version       string              `json:"version"`
	Specification string              `json:"specification"`
	ValidVectors  []ConformanceVector `json:"valid_vectors"`
	InvalidCases  []InvalidWireCase   `json:"invalid_cases"`
}

type InvalidWireCase struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	SpecSection string `json:"spec_section"`
	SpecApprox  bool   `json:"spec_approx,omitempty"`
	Description string `json:"description"`
	Schema      string `json:"schema,omitempty"`
	BlindOnly   bool   `json:"blind_only,omitempty"`
	WireHex     string `json:"wire_hex"`
}

func inspectPresentFields(packet []byte) []uint32 {
	var presentFields []uint32
	pos := 0
	n := len(packet)
	for pos < n {
		tag, tn := DecodeVarint(packet[pos:])
		if tn <= 0 {
			break
		}
		pos += tn
		fnum := uint32(tag >> 4)
		wtype := uint8(tag & 0x0F)
		presentFields = append(presentFields, fnum)
		nextPos, err := SkipValue(packet, pos, wtype)
		if err != nil {
			break
		}
		pos = nextPos
	}
	return presentFields
}

func floatBitsEqual32(a, b float32) bool {
	if math.IsNaN(float64(a)) && math.IsNaN(float64(b)) {
		return math.Float32bits(a) == math.Float32bits(b)
	}
	return math.Float32bits(a) == math.Float32bits(b)
}

func floatBitsEqual64(a, b float64) bool {
	if math.IsNaN(a) && math.IsNaN(b) {
		return math.Float64bits(a) == math.Float64bits(b)
	}
	return math.Float64bits(a) == math.Float64bits(b)
}

func assertAllTypesEqual(t *testing.T, caseName string, got, want *TestAllTypes) {
	t.Helper()
	if got.F1Uint32 != want.F1Uint32 ||
		got.F2Uint64 != want.F2Uint64 ||
		got.F3Sint32 != want.F3Sint32 ||
		got.F4Sint64 != want.F4Sint64 ||
		got.F5Bool != want.F5Bool ||
		got.F6String != want.F6String ||
		!bytes.Equal(got.F7Bytes, want.F7Bytes) ||
		!floatBitsEqual32(got.F13Float32, want.F13Float32) ||
		!floatBitsEqual64(got.F14Float64, want.F14Float64) ||
		got.F15Fixed32 != want.F15Fixed32 ||
		got.F16Fixed64 != want.F16Fixed64 ||
		got.F20OverflowStr != want.F20OverflowStr {
		t.Fatalf("[%s] scalar mismatch:\ngot:  %+v\nwant: %+v", caseName, got, want)
	}
	if !reflect.DeepEqual(got.F8SubMsg, want.F8SubMsg) {
		t.Fatalf("[%s] F8SubMsg mismatch: got %+v, want %+v", caseName, got.F8SubMsg, want.F8SubMsg)
	}
	if len(got.F9StringArr) != len(want.F9StringArr) || (len(got.F9StringArr) > 0 && !reflect.DeepEqual(got.F9StringArr, want.F9StringArr)) {
		t.Fatalf("[%s] F9StringArr mismatch: got %v, want %v", caseName, got.F9StringArr, want.F9StringArr)
	}
	if len(got.F10Uint32Arr) != len(want.F10Uint32Arr) || (len(got.F10Uint32Arr) > 0 && !reflect.DeepEqual(got.F10Uint32Arr, want.F10Uint32Arr)) {
		t.Fatalf("[%s] F10Uint32Arr mismatch: got %v, want %v", caseName, got.F10Uint32Arr, want.F10Uint32Arr)
	}
	if len(got.F11SubMsgArr) != len(want.F11SubMsgArr) || (len(got.F11SubMsgArr) > 0 && !reflect.DeepEqual(got.F11SubMsgArr, want.F11SubMsgArr)) {
		t.Fatalf("[%s] F11SubMsgArr mismatch: got %v, want %v", caseName, got.F11SubMsgArr, want.F11SubMsgArr)
	}
	if len(got.F12MapStrUint) != len(want.F12MapStrUint) || (len(got.F12MapStrUint) > 0 && !reflect.DeepEqual(got.F12MapStrUint, want.F12MapStrUint)) {
		t.Fatalf("[%s] F12MapStrUint mismatch: got %v, want %v", caseName, got.F12MapStrUint, want.F12MapStrUint)
	}
}

// verifyAllTypesAcrossEngines verifies a TestAllTypes instance across:
//  1. Table-Driven Marshal / Unmarshal (safe copy)
//  2. Table-Driven UnmarshalZeroCopy (zero-copy strings/bytes)
//  3. Header-Hop Field Readers (ReadUint, ReadInt, ReadBool, ReadString, ReadBytes,
//     ReadStringArr, ReadUint32Arr, ReadSubMsg, ReadSubMsgArrElem, LookupMapStringUint,
//     ReadFloat32, ReadFloat64, plus LocateField for fields >14)
//  4. Schema-less DecodeBlind
func verifyAllTypesAcrossEngines(t *testing.T, name, category, desc string, msg *TestAllTypes) ConformanceVector {
	t.Helper()
	wire, err := MarshalDeterministic(msg)
	if err != nil {
		t.Fatalf("[%s] MarshalDeterministic failed: %v", name, err)
	}

	// 1. Safe Unmarshal
	var gotSafe TestAllTypes
	if err := Unmarshal(wire, &gotSafe); err != nil {
		t.Fatalf("[%s] Unmarshal failed: %v", name, err)
	}
	assertAllTypesEqual(t, name+"/Safe", &gotSafe, msg)

	// 2. Zero-Copy Unmarshal
	var gotZC TestAllTypes
	if err := UnmarshalZeroCopy(wire, &gotZC); err != nil {
		t.Fatalf("[%s] UnmarshalZeroCopy failed: %v", name, err)
	}
	assertAllTypesEqual(t, name+"/ZeroCopy", &gotZC, msg)

	// 3. Header-Hop Field Readers
	if u1, ok := ReadUint(wire, 1); !ok || uint32(u1) != msg.F1Uint32 {
		t.Fatalf("[%s] ReadUint(1) = (%d, %v), want %d", name, u1, ok, msg.F1Uint32)
	}
	if u2, ok := ReadUint(wire, 2); !ok || u2 != msg.F2Uint64 {
		t.Fatalf("[%s] ReadUint(2) = (%d, %v), want %d", name, u2, ok, msg.F2Uint64)
	}
	if i3, ok := ReadInt(wire, 3); !ok || int32(i3) != msg.F3Sint32 {
		t.Fatalf("[%s] ReadInt(3) = (%d, %v), want %d", name, i3, ok, msg.F3Sint32)
	}
	if i4, ok := ReadInt(wire, 4); !ok || i4 != msg.F4Sint64 {
		t.Fatalf("[%s] ReadInt(4) = (%d, %v), want %d", name, i4, ok, msg.F4Sint64)
	}
	if b5, ok := ReadBool(wire, 5); !ok || b5 != msg.F5Bool {
		t.Fatalf("[%s] ReadBool(5) = (%v, %v), want %v", name, b5, ok, msg.F5Bool)
	}
	if s6, ok := ReadString(wire, 6); !ok || s6 != msg.F6String {
		t.Fatalf("[%s] ReadString(6) = (%q, %v), want %q", name, s6, ok, msg.F6String)
	}
	if s6zc, ok := ReadStringZeroCopy(wire, 6); !ok || s6zc != msg.F6String {
		t.Fatalf("[%s] ReadStringZeroCopy(6) = (%q, %v), want %q", name, s6zc, ok, msg.F6String)
	}
	if b7, ok := ReadBytes(wire, 7); !ok || !bytes.Equal(b7, msg.F7Bytes) {
		t.Fatalf("[%s] ReadBytes(7) mismatch", name)
	}
	if msg.F8SubMsg != nil {
		sub, ok := ReadSubMsg(wire, 8)
		if !ok {
			t.Fatalf("[%s] ReadSubMsg(8) failed", name)
		}
		if lbl, ok := ReadString(sub, 2); !ok || lbl != msg.F8SubMsg.Label {
			t.Fatalf("[%s] ReadSubMsg(8).Label = %q, want %q", name, lbl, msg.F8SubMsg.Label)
		}
	}
	if sa9, ok := ReadStringArr(wire, 9); !ok || (len(sa9) > 0 && !reflect.DeepEqual(sa9, msg.F9StringArr)) {
		t.Fatalf("[%s] ReadStringArr(9) = %v, want %v", name, sa9, msg.F9StringArr)
	}
	if ua10, ok := ReadUint32Arr(wire, 10); !ok || (len(ua10) > 0 && !reflect.DeepEqual(ua10, msg.F10Uint32Arr)) {
		t.Fatalf("[%s] ReadUint32Arr(10) = %v, want %v", name, ua10, msg.F10Uint32Arr)
	}
	for idx, wantElem := range msg.F11SubMsgArr {
		elemBytes, ok := ReadSubMsgArrElem(wire, 11, idx)
		if !ok {
			t.Fatalf("[%s] ReadSubMsgArrElem(11, %d) failed", name, idx)
		}
		if gotLbl, ok := ReadString(elemBytes, 2); !ok || gotLbl != wantElem.Label {
			t.Fatalf("[%s] elem[%d].Label = %q, want %q", name, idx, gotLbl, wantElem.Label)
		}
	}
	for k, wantVal := range msg.F12MapStrUint {
		gotVal, ok := LookupMapStringUint(wire, 12, k)
		if !ok || gotVal != wantVal {
			t.Fatalf("[%s] LookupMapStringUint(12, %q) = (%d, %v), want %d", name, k, gotVal, ok, wantVal)
		}
	}
	if _, ok := LookupMapStringUint(wire, 12, "__nonexistent_key__"); ok {
		t.Fatalf("[%s] LookupMapStringUint found nonexistent key", name)
	}
	if f13, ok := ReadFloat32(wire, 13); !ok || !floatBitsEqual32(f13, msg.F13Float32) {
		t.Fatalf("[%s] ReadFloat32(13) = %v, want %v", name, f13, msg.F13Float32)
	}
	if f14, ok := ReadFloat64(wire, 14); !ok || !floatBitsEqual64(f14, msg.F14Float64) {
		t.Fatalf("[%s] ReadFloat64(14) = %v, want %v", name, f14, msg.F14Float64)
	}
	// Overflow field (>14) lookup via LocateField
	if s20, ok := ReadString(wire, 20); !ok || s20 != msg.F20OverflowStr {
		t.Fatalf("[%s] ReadString(20 overflow) = (%q, %v), want %q", name, s20, ok, msg.F20OverflowStr)
	}

	// 4. Schema-less DecodeBlind
	blindMap, err := DecodeBlind(wire)
	if err != nil {
		t.Fatalf("[%s] DecodeBlind failed: %v", name, err)
	}
	if gotU1, ok := blindMap["field_1"].(uint64); !ok || gotU1 != uint64(msg.F1Uint32) {
		t.Fatalf("[%s] DecodeBlind field_1 = (%T %v), want uint64(%d)", name, blindMap["field_1"], blindMap["field_1"], msg.F1Uint32)
	}
	if gotU2, ok := blindMap["field_2"].(uint64); !ok || gotU2 != msg.F2Uint64 {
		t.Fatalf("[%s] DecodeBlind field_2 = (%T %v), want uint64(%d)", name, blindMap["field_2"], blindMap["field_2"], msg.F2Uint64)
	}
	if gotI3, ok := blindMap["field_3"].(int64); !ok || gotI3 != int64(msg.F3Sint32) {
		t.Fatalf("[%s] DecodeBlind field_3 = (%T %v), want int64(%d)", name, blindMap["field_3"], blindMap["field_3"], msg.F3Sint32)
	}
	if gotI4, ok := blindMap["field_4"].(int64); !ok || gotI4 != msg.F4Sint64 {
		t.Fatalf("[%s] DecodeBlind field_4 = (%T %v), want int64(%d)", name, blindMap["field_4"], blindMap["field_4"], msg.F4Sint64)
	}
	// Omit NaN/Inf from JSON-serialized ExpectedBlind since standard JSON does not support NaN/Inf
	jsonSafeBlind := blindMap
	if math.IsNaN(float64(msg.F13Float32)) || math.IsInf(float64(msg.F13Float32), 0) ||
		math.IsNaN(msg.F14Float64) || math.IsInf(msg.F14Float64, 0) {
		jsonSafeBlind = nil
	}

	present := inspectPresentFields(wire)
	return ConformanceVector{
		Name:          name,
		Category:      category,
		Description:   desc,
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(wire),
		WireByteLen:   len(wire),
		PresentFields: present,
		ExpectedBlind: jsonSafeBlind,
	}
}

// ============================================================================
// 2. Full Conformance Corpus Generation & Execution
// ============================================================================

func TestProtobufStyleConformanceCorpus(t *testing.T) {
	var vectors []ConformanceVector

	// ------------------------------------------------------------------------
	// Category A: Prefix-Varint (TZCNT) Exact Bit-Width Boundaries
	// ------------------------------------------------------------------------
	varintCases := []struct {
		name string
		desc string
		u32  uint32
		u64  uint64
	}{
		{"varint_zero", "TZCNT=0 minimum (0 -> 1 byte 0x01)", 0, 0},
		{"varint_1b_max_127", "TZCNT=0 maximum (127 -> 1 byte 0xFF)", 127, 127},
		{"varint_2b_min_128", "TZCNT=1 minimum (128 -> 2 bytes)", 128, 128},
		{"varint_2b_max_16383", "TZCNT=1 maximum (16383 -> 2 bytes 0xFF 0xFF)", 16383, 16383},
		{"varint_4b_min_16384", "TZCNT=2 minimum (16384 -> 4 bytes)", 16384, 16384},
		{"varint_4b_max_536870911", "TZCNT=2 maximum (536870911 -> 4 bytes)", 536870911, 536870911},
		{"varint_9b_min_536870912", "TZCNT>=3 minimum (536870912 -> 9 bytes with 0x00 prefix)", math.MaxUint32, 536870912},
		{"varint_9b_max_uint64", "TZCNT>=3 maximum (MaxUint64 -> 9 bytes 0x00 + 8x0xFF)", math.MaxUint32, math.MaxUint64},
	}
	for _, tc := range varintCases {
		msg := &TestAllTypes{
			F1Uint32: tc.u32,
			F2Uint64: tc.u64,
		}
		vectors = append(vectors, verifyAllTypesAcrossEngines(t, tc.name, "A_PrefixVarintBoundaries", tc.desc, msg))
	}

	// Explicit Overlong 2-Byte Prefix-Varint Conformance (used by single-pass length backpatching)
	{
		var rawOverlong [2]byte
		PutOverlong2BVarint(rawOverlong[:], 42) // 42 < 128 encoded as 2-byte TZCNT=1 varint
		v, n := DecodeVarint(rawOverlong[:])
		if n != 2 || v != 42 {
			t.Fatalf("Overlong 2B varint failed: got (%d, %d), want (42, 2)", v, n)
		}
	}

	// ------------------------------------------------------------------------
	// Category B: ZigZag Signed Integer Boundaries
	// ------------------------------------------------------------------------
	zigzagCases := []struct {
		name string
		desc string
		i32  int32
		i64  int64
	}{
		{"zigzag_minus_one", "ZigZag(-1) == 1 (1 byte)", -1, -1},
		{"zigzag_plus_one", "ZigZag(+1) == 2 (1 byte)", 1, 1},
		{"zigzag_1b_boundary_neg64", "ZigZag(-64) == 127 (max 1-byte signed)", -64, -64},
		{"zigzag_2b_boundary_pos64", "ZigZag(+64) == 128 (min 2-byte signed)", 64, 64},
		{"zigzag_2b_boundary_neg8192", "ZigZag(-8192) == 16383 (max 2-byte signed)", -8192, -8192},
		{"zigzag_4b_boundary_pos8192", "ZigZag(+8192) == 16384 (min 4-byte signed)", 8192, 8192},
		{"zigzag_int_min_max", "MinInt32 / MinInt64 and MaxInt32 / MaxInt64 extremes", math.MinInt32, math.MinInt64},
		{"zigzag_int_max_extremes", "MaxInt32 and MaxInt64", math.MaxInt32, math.MaxInt64},
	}
	for _, tc := range zigzagCases {
		msg := &TestAllTypes{
			F3Sint32: tc.i32,
			F4Sint64: tc.i64,
		}
		vectors = append(vectors, verifyAllTypesAcrossEngines(t, tc.name, "B_ZigZagSignedBoundaries", tc.desc, msg))
	}

	// ------------------------------------------------------------------------
	// Category C: IEEE-754 Float32 / Float64 & Fixed32 / Fixed64 Special Values
	// ------------------------------------------------------------------------
	negZero32 := math.Float32frombits(0x80000000)
	negZero64 := math.Float64frombits(0x8000000000000000)
	floatCases := []struct {
		name string
		desc string
		f32  float32
		f64  float64
		fx32 uint32
		fx64 uint64
	}{
		{"float_negative_zero", "IEEE-754 negative zero (-0.0) sign-bit preservation", negZero32, negZero64, 0, 0},
		{"float_pos_infinity", "IEEE-754 +Inf in float32 and float64", float32(math.Inf(1)), math.Inf(1), 0xDEADBEEF, 0xCAFEBABE12345678},
		{"float_neg_infinity", "IEEE-754 -Inf in float32 and float64", float32(math.Inf(-1)), math.Inf(-1), math.MaxUint32, math.MaxUint64},
		{"float_nan_canonical", "IEEE-754 quiet NaN bit-pattern preservation", float32(math.NaN()), math.NaN(), 1, 1},
		{"float_subnormal_and_max", "SmallestNonzero subnormal and MaxFloat", math.SmallestNonzeroFloat32, math.SmallestNonzeroFloat64, 42, 99},
		{"float_max_values", "MaxFloat32 and MaxFloat64", math.MaxFloat32, math.MaxFloat64, 123456, 9876543210},
	}
	for _, tc := range floatCases {
		msg := &TestAllTypes{
			F13Float32: tc.f32,
			F14Float64: tc.f64,
			F15Fixed32: tc.fx32,
			F16Fixed64: tc.fx64,
		}
		vectors = append(vectors, verifyAllTypesAcrossEngines(t, tc.name, "C_IEEE754FloatsAndFixed", tc.desc, msg))
	}

	// ------------------------------------------------------------------------
	// Category D: Strings, UTF-8 Multilingual, Embedded NULs, 127B/128B Transition
	// ------------------------------------------------------------------------
	str127 := string(bytes.Repeat([]byte{'a'}, 127))
	str128 := string(bytes.Repeat([]byte{'b'}, 128))
	stringCases := []struct {
		name string
		desc string
		s    string
		b    []byte
		arr  []string
	}{
		{"string_utf8_multilingual_emoji", "UTF-8 CJK, Arabic, Emoji, and embedded NUL byte", "こんにちは世界 🌍🚀 مرحبا \x00 null-inside", []byte{0x00, 0xFF, 0x7F, 0x80, 0x01}, []string{"αβγ", "🚀", "", "end"}},
		{"string_len_127_max_1b_varint", "127-byte string (maximum 1-byte Prefix-Varint length)", str127, []byte(str127), []string{str127}},
		{"string_len_128_min_2b_varint", "128-byte string (minimum 2-byte Prefix-Varint length)", str128, []byte(str128), []string{str128}},
	}
	for _, tc := range stringCases {
		msg := &TestAllTypes{
			F6String:    tc.s,
			F7Bytes:     tc.b,
			F9StringArr: tc.arr,
		}
		vectors = append(vectors, verifyAllTypesAcrossEngines(t, tc.name, "D_StringsAndBytesBoundaries", tc.desc, msg))
	}

	// ------------------------------------------------------------------------
	// Category E: Container Length Prefix Boundaries (<=127B 1-Byte vs >=128B 2-Byte)
	// ------------------------------------------------------------------------
	{
		enc := NewEncoder(512)
		payload252 := string(bytes.Repeat([]byte{'x'}, 252))
		enc.WriteString(1, payload252)
		pkt255 := append([]byte(nil), enc.Finish()...)
		if s, ok := ReadString(pkt255, 1); !ok || s != payload252 {
			t.Fatalf("ReadString on 255B packet failed")
		}
		blind255, err := DecodeBlind(pkt255)
		if err != nil {
			t.Fatalf("DecodeBlind on 255B packet failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "container_len_252_string_packet",
			Category:      "E_ContainerLengthBoundaries",
			Description:   "Single string field with 252-byte payload (1B tag + 2B Prefix-Varint length + 252B UTF-8 = 255B total)",
			Schema:        "ManualSingleString",
			WireHex:       hex.EncodeToString(pkt255),
			WireByteLen:   len(pkt255),
			PresentFields: inspectPresentFields(pkt255),
			ExpectedBlind: blind255,
		})

		enc.Reset()
		payload253 := string(bytes.Repeat([]byte{'y'}, 253))
		enc.WriteString(1, payload253)
		pkt256 := append([]byte(nil), enc.Finish()...)
		if s, ok := ReadString(pkt256, 1); !ok || s != payload253 {
			t.Fatalf("ReadString on 256B packet failed")
		}
		blind256, err := DecodeBlind(pkt256)
		if err != nil {
			t.Fatalf("DecodeBlind on 256B packet failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "container_len_253_string_packet",
			Category:      "E_ContainerLengthBoundaries",
			Description:   "Single string field with 253-byte payload (1B tag + 2B Prefix-Varint length + 253B UTF-8 = 256B total)",
			Schema:        "ManualSingleString",
			WireHex:       hex.EncodeToString(pkt256),
			WireByteLen:   len(pkt256),
			PresentFields: inspectPresentFields(pkt256),
			ExpectedBlind: blind256,
		})
	}

	// ------------------------------------------------------------------------
	// Category F: Sparse Field Streams & TZCNT Header-Hop Lookup
	// ------------------------------------------------------------------------
	{
		// F1: Empty message (0 fields present -> 0-byte packet)
		enc := NewEncoder(16)
		emptyPkt := append([]byte(nil), enc.Finish()...)
		if len(emptyPkt) != 0 {
			t.Fatalf("Expected empty message to be 0 bytes, got %x", emptyPkt)
		}
		blindEmpty, err := DecodeBlind(emptyPkt)
		if err != nil || len(blindEmpty) != 0 {
			t.Fatalf("DecodeBlind on empty packet failed: %v", err)
		}
		var emptyAll TestAllTypes
		if err := Unmarshal(emptyPkt, &emptyAll); err != nil {
			t.Fatalf("Unmarshal on empty packet failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "sparse_empty_message",
			Category:      "F_SparseFieldsAndHeaderHop",
			Description:   "Empty message with 0 present fields (0 bytes on wire)",
			Schema:        "EmptyMessage",
			WireHex:       hex.EncodeToString(emptyPkt),
			WireByteLen:   len(emptyPkt),
			PresentFields: inspectPresentFields(emptyPkt),
			ExpectedBlind: blindEmpty,
		})

		// F2: Only Field #14 present
		enc.Reset()
		enc.WriteFloat64(14, 3.141592653589793)
		pktF14 := append([]byte(nil), enc.Finish()...)
		if v, ok := ReadFloat64(pktF14, 14); !ok || v != 3.141592653589793 {
			t.Fatalf("ReadFloat64(14) on single-field-14 packet failed")
		}
		for f := uint16(1); f <= 13; f++ {
			if _, _, ok := LocateField(pktF14, f); ok {
				t.Fatalf("Expected field %d to be absent", f)
			}
		}
		blindF14, err := DecodeBlind(pktF14)
		if err != nil {
			t.Fatalf("DecodeBlind failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "sparse_only_field_14",
			Category:      "F_SparseFieldsAndHeaderHop",
			Description:   "Only Field #14 present (testing early termination on absent lower fields 1..13)",
			Schema:        "SparseField14",
			WireHex:       hex.EncodeToString(pktF14),
			WireByteLen:   len(pktF14),
			PresentFields: inspectPresentFields(pktF14),
			ExpectedBlind: blindF14,
		})

		// F3: Odd fields only (#1, #3, #5, #7, #9, #11, #13)
		enc.Reset()
		enc.WriteUint(1, 101)
		enc.WriteInt(3, -303)
		enc.WriteBool(5, true)
		enc.WriteBytes(7, []byte{7, 7, 7})
		enc.WriteStringArr(9, []string{"nine-a", "nine-b"})
		enc.BeginSubMsgArr(11)
		enc.BeginSubMsgElem()
		enc.WriteUint(1, 1101)
		enc.WriteString(2, "elem-0")
		enc.EndSubMsgElem()
		enc.EndSubMsgArr()
		enc.WriteFloat32(13, 13.5)
		pktOdd := append([]byte(nil), enc.Finish()...)
		var gotOdd TestAllTypes
		if err := Unmarshal(pktOdd, &gotOdd); err != nil {
			t.Fatalf("Unmarshal odd sparse packet failed: %v", err)
		}
		if gotOdd.F1Uint32 != 101 || gotOdd.F3Sint32 != -303 || !gotOdd.F5Bool ||
			!bytes.Equal(gotOdd.F7Bytes, []byte{7, 7, 7}) || len(gotOdd.F11SubMsgArr) != 1 || gotOdd.F13Float32 != 13.5 {
			t.Fatalf("Odd sparse packet decode mismatch: %+v", gotOdd)
		}
		blindOdd, err := DecodeBlind(pktOdd)
		if err != nil {
			t.Fatalf("DecodeBlind odd sparse failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "sparse_odd_fields_1_3_5_7_9_11_13",
			Category:      "F_SparseFieldsAndHeaderHop",
			Description:   "Alternating odd fields (#1, #3, #5, #7, #9, #11, #13) testing branchless TZCNT header-hop lookup",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pktOdd),
			WireByteLen:   len(pktOdd),
			PresentFields: inspectPresentFields(pktOdd),
			ExpectedBlind: blindOdd,
		})
	}

	// ------------------------------------------------------------------------
	// Category G: SubMsg, WireSubMsgArr, WireMap
	// ------------------------------------------------------------------------
	{
		manySubMsgs := make([]AllTypesSubMsg, 20)
		for i := range manySubMsgs {
			manySubMsgs[i] = AllTypesSubMsg{
				ID:    uint32(1000 + i),
				Label: "submsg-element-padding-for-length-prefixed-array",
				Flag:  i%2 == 0,
				Score: int64(-5000 * i),
			}
		}
		msgLargeArr := &TestAllTypes{
			F1Uint32:     77,
			F8SubMsg:     &AllTypesSubMsg{ID: 888, Label: "nested-child", Flag: true, Score: -99999},
			F11SubMsgArr: manySubMsgs,
			F12MapStrUint: map[string]uint64{
				"":                 0,
				"a":                1,
				"alpha":            127,
				"alpha_extended":   128,
				"beta":             16384,
				"omega_max_uint64": math.MaxUint64,
				"🚀_unicode_key":    42,
			},
			F20OverflowStr: "overflow-field-20-value",
		}
		vectors = append(vectors, verifyAllTypesAcrossEngines(
			t,
			"complex_submsg_arr_and_sorted_map",
			"G_NestedSubMsgArrAndMap",
			"20-element WireSubMsgArr, WireSubMsg, sorted WireMap lookup, and Field #20",
			msgLargeArr,
		))
	}

	// ------------------------------------------------------------------------
	// Category H: Self-Describing Field #0 Inline Schema (Full & Sparse)
	// ------------------------------------------------------------------------
	{
		// Sparse packet with Field #0 inline schema (SchemaMeta) for only 3 present fields: #2, #5, #14
		enc := NewEncoder(128)
		enc.WriteRaw((&SchemaMeta{
			TypeName: "SparseTelemetry",
			Fields: map[uint32]string{
				2:  "uptime_sec",
				5:  "active",
				14: "cpu_load",
			},
		}).AppendField0(nil, true))
		enc.WriteUint(2, 99887766)
		enc.WriteBool(5, true)
		enc.WriteFloat64(14, 0.875)
		pktSelfDesc := append([]byte(nil), enc.Finish()...)

		blindSelf, err := DecodeBlind(pktSelfDesc)
		if err != nil {
			t.Fatalf("DecodeBlind on sparse Field #0 failed: %v", err)
		}
		if blindSelf["uptime_sec"] != uint64(99887766) || blindSelf["active"] != true || blindSelf["cpu_load"] != 0.875 {
			t.Fatalf("DecodeBlind Field #0 sparse mismatch: %+v", blindSelf)
		}
		metaRead, ok := ReadField0SchemaMeta(pktSelfDesc)
		if !ok || metaRead.TypeName != "SparseTelemetry" || metaRead.Fields[14] != "cpu_load" {
			t.Fatalf("ReadField0SchemaMeta mismatch: (%+v, %v)", metaRead, ok)
		}
		// Verify O(1) header-hop lookup works identically when Field #0 is present!
		if u, ok := ReadUint(pktSelfDesc, 2); !ok || u != 99887766 {
			t.Fatalf("ReadUint(2) with Field #0 failed: got (%d, %v)", u, ok)
		}
		if b, ok := ReadBool(pktSelfDesc, 5); !ok || !b {
			t.Fatalf("ReadBool(5) with Field #0 failed")
		}
		if f, ok := ReadFloat64(pktSelfDesc, 14); !ok || f != 0.875 {
			t.Fatalf("ReadFloat64(14) with Field #0 failed")
		}
		// Also verify table-driven Unmarshal skips Field #0 cleanly!
		var dstAll TestAllTypes
		if err := Unmarshal(pktSelfDesc, &dstAll); err != nil {
			t.Fatalf("Unmarshal on packet with Field #0 failed: %v", err)
		}
		if dstAll.F2Uint64 != 99887766 || !dstAll.F5Bool || dstAll.F14Float64 != 0.875 {
			t.Fatalf("Unmarshal with Field #0 mismatch: %+v", dstAll)
		}

		vectors = append(vectors, ConformanceVector{
			Name:          "self_describing_field0_sparse",
			Category:      "H_SelfDescribingField0",
			Description:   "Self-describing packet with Field #0 (WireSubMsg SchemaMeta) naming sparse fields #2, #5, #14",
			Schema:        "SelfDescribingSparse",
			WireHex:       hex.EncodeToString(pktSelfDesc),
			WireByteLen:   len(pktSelfDesc),
			PresentFields: inspectPresentFields(pktSelfDesc),
			ExpectedBlind: blindSelf,
		})

		// H2: Self-describing TestAllTypes packet with high Protobuf field numbers (65536, 65537, 536870911)
		// testing ReadField0SchemaMeta, DecodeBlind, unknown-field skipping above 65535, and uint16 wraparound guard
		// (65536 = 0x10000 must not alias Field #0; 65537 = 0x10001 must not alias Field #1).
		var pktHighFields []byte
		pktHighFields = (&SchemaMeta{
			TypeName: "TestAllTypesHighFields",
			Fields: map[uint32]string{
				1:         "f1_uint32",
				6:         "f6_string",
				65536:     "high_alias_0",
				65537:     "high_alias_1",
				536870911: "max_proto_field",
			},
		}).AppendField0(pktHighFields, true)
		pktHighFields = appendTag(pktHighFields, 1, WireUint)
		pktHighFields = AppendVarint(pktHighFields, 42)
		pktHighFields = appendTag(pktHighFields, 6, WireString)
		pktHighFields = AppendVarint(pktHighFields, uint64(len("kept-field-6")))
		pktHighFields = append(pktHighFields, "kept-field-6"...)
		pktHighFields = AppendVarint(pktHighFields, (uint64(65536)<<4)|uint64(WireUint))
		pktHighFields = AppendVarint(pktHighFields, 12345)
		pktHighFields = AppendVarint(pktHighFields, (uint64(65537)<<4)|uint64(WireUint))
		pktHighFields = AppendVarint(pktHighFields, 99999)
		pktHighFields = AppendVarint(pktHighFields, (uint64(536870911)<<4)|uint64(WireFixed64))
		pktHighFields = append(pktHighFields, 0xef, 0xbe, 0xad, 0xde, 0xbe, 0xba, 0xfe, 0xca)

		metaHigh, ok := ReadField0SchemaMeta(pktHighFields)
		if !ok || metaHigh.Fields[65536] != "high_alias_0" || metaHigh.Fields[65537] != "high_alias_1" || metaHigh.Fields[536870911] != "max_proto_field" {
			t.Fatalf("ReadField0SchemaMeta on high fields packet failed: (%+v, %v)", metaHigh, ok)
		}
		blindHigh, err := DecodeBlind(pktHighFields)
		if err != nil {
			t.Fatalf("DecodeBlind on high fields packet failed: %v", err)
		}
		if blindHigh["f1_uint32"] != uint64(42) || blindHigh["high_alias_0"] != uint64(12345) ||
			blindHigh["high_alias_1"] != uint64(99999) || blindHigh["max_proto_field"] != uint64(0xcafebabedeadbeef) {
			t.Fatalf("DecodeBlind high fields mismatch: %+v", blindHigh)
		}
		var dstHigh TestAllTypes
		if err := Unmarshal(pktHighFields, &dstHigh); err != nil {
			t.Fatalf("Unmarshal on high fields packet failed: %v", err)
		}
		if dstHigh.F1Uint32 != 42 || dstHigh.F6String != "kept-field-6" {
			t.Fatalf("Unmarshal high fields aliased or corrupted fields: %+v", dstHigh)
		}
		if u1, ok := ReadUint(pktHighFields, 1); !ok || u1 != 42 {
			t.Fatalf("ReadUint(1) on high fields packet aliased 65537: got (%d, %v), want 42", u1, ok)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "self_describing_high_field_numbers_wraparound_guard",
			Category:      "H_SelfDescribingField0",
			Description:   "Self-describing TestAllTypes packet with unknown high field numbers 65536 (0x10000), 65537 (0x10001), and 536870911 (max 29-bit Protobuf field) verifying no uint16 wraparound aliasing",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pktHighFields),
			WireByteLen:   len(pktHighFields),
			PresentFields: inspectPresentFields(pktHighFields),
			ExpectedBlind: blindHigh,
		})
	}

	// ------------------------------------------------------------------------
	// Category I: Canonical PeerUpdate Cross-Engine Equivalence
	// (Encoder vs Table-Driven Marshal vs Plugin MarshalOmniBufAppend vs Opaque API)
	// ------------------------------------------------------------------------
	{
		sample := SamplePeerUpdate()
		pbSample := &pb.PeerUpdate{
			Asn:       sample.ASN,
			RouterId:  sample.RouterID,
			Active:    sample.Active,
			UptimeSec: sample.UptimeSec,
			RssiDbm:   sample.RssiDbm,
			CpuLoad:   sample.CPULoad,
			Tags:      sample.Tags,
			Prefixes:  sample.Prefixes,
			Location: &pb.Location{
				Region:     sample.Location.Region,
				Datacenter: sample.Location.Datacenter,
				City:       sample.Location.City,
				Rack:       sample.Location.Rack,
				Latitude:   sample.Location.Latitude,
				Longitude:  sample.Location.Longitude,
			},
			Neighbors: []*pb.Neighbor{
				{PeerAsn: 3356, Router: "ae0.fra1.level3.net", LatencyUs: 850, Established: true},
				{PeerAsn: 1299, Router: "ffm-b5-link.telia.net", LatencyUs: 920, Established: true},
				{PeerAsn: 174, Router: "be2040.ccr41.fra03.atlas.cogentco.com", LatencyUs: 1120, Established: true},
				{PeerAsn: 2914, Router: "ae-12.r24.frnkge08.de.bb.gin.ntt.net", LatencyUs: 980, Established: false},
			},
			Sequence: sample.Sequence,
		}

		enc := NewEncoder(512)
		wireEncoder := append([]byte(nil), EncodePeerOmniBuf(enc, &sample, false)...)
		wireDirect := EncodePeerOmniBufDirect(nil, &sample)
		wireTable, err := Marshal(pbSample)
		if err != nil {
			t.Fatalf("Table Marshal failed: %v", err)
		}
		wirePlugin := pbSample.MarshalOmniBufAppend(nil)

		if !bytes.Equal(wireEncoder, wireDirect) || !bytes.Equal(wireEncoder, wireTable) {
			t.Fatalf("3-way non-omitting encoder byte-for-byte equivalence failed:\nEncoder: %d B\nDirect:  %d B\nTable:   %d B",
				len(wireEncoder), len(wireDirect), len(wireTable))
		}
		// Plugin codegen omits proto3 implicit zero values (Neighbors[3].Established == false -> 1 byte smaller).
		if len(wirePlugin) != len(wireEncoder)-1 {
			t.Fatalf("plugin MarshalOmniBufAppend len = %d B, want %d B (omitting false bool)", len(wirePlugin), len(wireEncoder)-1)
		}
		var roundTripPlugin PeerUpdate
		if err := DecodePeerOmniBufInto(wirePlugin, &roundTripPlugin, false); err != nil {
			t.Fatalf("DecodePeerOmniBufInto(wirePlugin) failed: %v", err)
		}
		if !reflect.DeepEqual(roundTripPlugin, sample) {
			t.Fatalf("plugin sparse wire decode mismatch:\ngot:  %#v\nwant: %#v", roundTripPlugin, sample)
		}
		// When no proto3 zero fields exist, Plugin matches Encoder byte-for-byte.
		allNonZeroSample := sample
		allNonZeroSample.Neighbors = append([]Neighbor(nil), sample.Neighbors...)
		allNonZeroSample.Neighbors[3].Established = true
		allNonZeroPB := SamplePBPeerUpdate(&allNonZeroSample)
		if !bytes.Equal(EncodePeerOmniBufDirect(nil, &allNonZeroSample), allNonZeroPB.MarshalOmniBufAppend(nil)) {
			t.Fatalf("plugin MarshalOmniBufAppend diverged from Direct on fully non-zero PeerUpdate")
		}

		blindPeer, err := DecodeBlind(wireEncoder)
		if err != nil {
			t.Fatalf("DecodeBlind on PeerUpdate failed: %v", err)
		}
		vectors = append(vectors, ConformanceVector{
			Name:          "peer_update_canonical_4way_equivalent",
			Category:      "I_CanonicalPeerUpdate",
			Description:   "Canonical BGP PeerUpdate verified byte-for-byte identical across Encoder, Direct, Table, and protoc-gen-omnibuf Plugin",
			Schema:        "PeerUpdate",
			WireHex:       hex.EncodeToString(wireEncoder),
			WireByteLen:   len(wireEncoder),
			PresentFields: inspectPresentFields(wireEncoder),
			ExpectedBlind: blindPeer,
		})
	}

	// ------------------------------------------------------------------------
	// Category J: Deep Nested Message Edge Cases
	// (Recursive Self-Referential Trees, Nested WireSubMsgArr inside WireSubMsgArr,
	//  Empty vs Nil Sub-Messages, and MaxNestingDepth Boundary)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildNestedEdgeCaseVectors(t)...)

	// ------------------------------------------------------------------------
	// Category K: Message Concatenation (append(msgA, msgB...)) & Out-of-Order Fields
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildConcatAndOutOfOrderVectors(t)...)

	// ------------------------------------------------------------------------
	// Category L: Selective Field Mutation & Size-Changing Wire Splicing
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildSelectiveSpliceVectors(t)...)

	// ------------------------------------------------------------------------
	// Category M: Edge cases (UTF-8 boundaries, integer extremes, empty
	// collections, overlong varints)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildEdgeCaseVectors(t)...)

	// ------------------------------------------------------------------------
	// Category N: Cold-Review Hardening Vectors (>16 KiB shifts, >127 elements,
	// -0.0 in submessages, mismatched wire types, high ExtType, Field #0 scoping)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildReviewLearningVectors(t)...)

	// ------------------------------------------------------------------------
	// Category O: Multi-Language Audit Hardening Vectors (UTF-8 vs UTF-16 map
	// sort order, >53-bit integer precision, 4-segment concatenation, bool-keyed
	// nested container maps, float formatting thresholds, 18-level TreeNode)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildAuditHardeningVectors(t)...)

	// ------------------------------------------------------------------------
	// Category P: Protobuf Editions (2023, 2024, and 2026)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildEditionsVectors(t)...)

	// ------------------------------------------------------------------------
	// Category Q: SIMD Boundaries, 9-Byte Tags, Field #0 Merge & Depth Limits
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildEdgeHardeningVectors(t)...)

	// ------------------------------------------------------------------------
	// Category R: Round 2 Adversarial Hardening (Overlong Field #0, All 8 Map
	// Key Types, JSON Escaping, Decimal Float Thresholds, Empty Containers,
	// Duplicate SubMsg Map Replacement, Segment Smuggling)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildRound2HardeningVectors(t)...)

	// ------------------------------------------------------------------------
	// Category S: Cross-Language Security Audit Regression Cases (Middle-Byte
	// UTF-8 Narrowing, Split Repeated Arrays, 64-Bit Duplicate Map Keys,
	// Signed-64 Negative Length/Count Traps, 7B Canonical OOM Bombs, Unknown
	// Field UTF-8, Inner Field #0 SubMsg Boundary Escape, Depth-32 Scalar Array)
	// ------------------------------------------------------------------------
	vectors = append(vectors, buildSecurityAuditVectors(t)...)

	allInvalid := append(buildInvalidWireCases(), buildEdgeInvalidWireCases()...)
	allInvalid = append(allInvalid, buildReviewInvalidWireCases()...)
	allInvalid = append(allInvalid, buildAuditInvalidWireCases()...)
	allInvalid = append(allInvalid, buildEditionsInvalidWireCases()...)
	allInvalid = append(allInvalid, buildEdgeHardeningInvalidWireCases()...)
	allInvalid = append(allInvalid, buildRound2InvalidWireCases()...)
	allInvalid = append(allInvalid, buildSecurityAuditInvalidWireCases()...)

	applySpecAnnotations(t, vectors, allInvalid)

	// Verify or update golden corpus file at testdata/conformance_corpus.json
	corpus := ConformanceCorpusFile{
		Version:       "2.1.0",
		Specification: "OmniBuf Wire Format v2.1 (TZCNT Prefix-Varints + 4-Bit Explicit WireTypes + Index-Free Concat-Compatible Stream)",
		ValidVectors:  vectors,
		InvalidCases:  allInvalid,
	}
	corpusBytes, err := json.MarshalIndent(corpus, "", "  ")
	if err != nil {
		t.Fatalf("marshal conformance corpus JSON: %v", err)
	}
	corpusPaths := []string{
		filepath.Join("..", "testdata", "conformance_corpus.json"),
		filepath.Join("..", "internal", "conformance", "conformance_corpus.json"),
	}
	if *updateGolden {
		for _, cp := range corpusPaths {
			if err := os.MkdirAll(filepath.Dir(cp), 0o750); err != nil {
				t.Fatalf("mkdir %s: %v", filepath.Dir(cp), err)
			}
			if err := os.WriteFile(cp, corpusBytes, 0o600); err != nil {
				t.Fatalf("write %s: %v", cp, err)
			}
			t.Logf("Updated %s (%d bytes)", cp, len(corpusBytes))
		}
	} else {
		for _, cp := range corpusPaths {
			wantCorpus, err := os.ReadFile(cp)
			if err != nil {
				t.Fatalf("read golden %s: %v (run `go test . -update-golden` to regenerate)", cp, err)
			}
			if !bytes.Equal(corpusBytes, wantCorpus) {
				t.Fatalf("golden %s differs from generated conformance corpus (run `go test . -update-golden` if wire format change was intentional)", cp)
			}
		}
		if !bytes.Equal(corpusBytes, conformance.EmbeddedCorpusJSON) {
			t.Fatalf("conformance.EmbeddedCorpusJSON differs from generated conformance corpus")
		}
	}
}

// ============================================================================
// 2B. Deep Nested Message Edge-Case Schemas & Conformance Builder
// ============================================================================

// TreeNode is a self-referential recursive schema testing:
//   - Direct pointer recursion (*TreeNode via WireSubMsg)
//   - Value slice recursion ([]TreeNode via WireSubMsgArr)
//   - Pointer slice recursion ([]*TreeNode via WireSubMsgArr)
//   - Nil vs empty sub-messages at arbitrary depths
type TreeNode struct {
	ID       uint32            `protobuf:"varint,1,opt,name=id,proto3" json:"id"`
	Name     string            `protobuf:"bytes,2,opt,name=name,proto3" json:"name"`
	Weight   int64             `protobuf:"zigzag64,3,opt,name=weight,proto3" json:"weight"`
	Primary  *TreeNode         `protobuf:"bytes,4,opt,name=primary,proto3" json:"primary"`
	Children []TreeNode        `protobuf:"bytes,5,rep,name=children,proto3" json:"children"`
	Branches []*TreeNode       `protobuf:"bytes,6,rep,name=branches,proto3" json:"branches"`
	Labels   map[string]uint64 `protobuf:"bytes,7,rep,name=labels,proto3" json:"labels"`
}

// Nested WireSubMsgArr inside WireSubMsgArr (3 levels of repeated sub-message arrays):
// Cluster -> []Rack (WireSubMsgArr) -> []Server (WireSubMsgArr) -> []NIC (WireSubMsgArr)
type NestedNIC struct {
	IfIndex uint32   `protobuf:"varint,1,opt,name=if_index,proto3"`
	MAC     string   `protobuf:"bytes,2,opt,name=mac,proto3"`
	IPs     []uint32 `protobuf:"varint,3,rep,packed,name=ips,proto3"`
}

type NestedServer struct {
	ServerID uint32      `protobuf:"varint,1,opt,name=server_id,proto3"`
	Hostname string      `protobuf:"bytes,2,opt,name=hostname,proto3"`
	NICs     []NestedNIC `protobuf:"bytes,3,rep,name=nics,proto3"`
}

type NestedRack struct {
	RackID  uint32         `protobuf:"varint,1,opt,name=rack_id,proto3"`
	Zone    string         `protobuf:"bytes,2,opt,name=zone,proto3"`
	Servers []NestedServer `protobuf:"bytes,3,rep,name=servers,proto3"`
}

type NestedCluster struct {
	ClusterName string       `protobuf:"bytes,1,opt,name=cluster_name,proto3"`
	Racks       []NestedRack `protobuf:"bytes,2,rep,name=racks,proto3"`
	Epoch       uint64       `protobuf:"varint,3,opt,name=epoch,proto3"`
}

func buildNestedEdgeCaseVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector

	// J1: 6-Level Recursive Self-Referential Tree (mixed *TreeNode, []TreeNode, []*TreeNode, nil, empty)
	tree := &TreeNode{
		ID:     1,
		Name:   "root",
		Weight: -100,
		Primary: &TreeNode{
			ID:     2,
			Name:   "level-2-primary",
			Weight: 200,
			Primary: &TreeNode{
				ID:     3,
				Name:   "level-3-primary",
				Weight: -300,
				Children: []TreeNode{
					{
						ID:   4,
						Name: "level-4-child-a",
						Branches: []*TreeNode{
							{
								ID:     5,
								Name:   "level-5-branch",
								Weight: 500,
								Primary: &TreeNode{
									ID:     6,
									Name:   "level-6-leaf",
									Labels: map[string]uint64{"depth": 6, "leaf": 1},
								},
							},
							{}, // empty non-nil struct in []*TreeNode
						},
					},
					{}, // completely zero-valued TreeNode inside []TreeNode
				},
			},
		},
		Children: []TreeNode{
			{ID: 10, Name: "sibling-1", Weight: 42},
			{ID: 11, Name: "sibling-2-with-empty-primary", Primary: &TreeNode{}},
		},
		Branches: []*TreeNode{
			{ID: 20, Name: "branch-ptr-1", Labels: map[string]uint64{"ok": 1}},
		},
		Labels: map[string]uint64{"root": 1, "version": 2},
	}

	wireTree, err := MarshalDeterministic(tree)
	if err != nil {
		t.Fatalf("MarshalDeterministic recursive TreeNode failed: %v", err)
	}
	var gotTree TreeNode
	if err := Unmarshal(wireTree, &gotTree); err != nil {
		t.Fatalf("Unmarshal recursive TreeNode failed: %v", err)
	}
	// Note: Primary: &TreeNode{} (all zero values) encodes as a 2-byte empty sub-message (0x00 0x00)
	// and unmarshals into a non-nil &TreeNode{}. Verify deep structure and leaf values:
	if gotTree.Primary == nil || gotTree.Primary.Primary == nil ||
		len(gotTree.Primary.Primary.Children) != 2 ||
		len(gotTree.Primary.Primary.Children[0].Branches) != 2 ||
		gotTree.Primary.Primary.Children[0].Branches[0].Primary == nil ||
		gotTree.Primary.Primary.Children[0].Branches[0].Primary.Name != "level-6-leaf" ||
		gotTree.Primary.Primary.Children[0].Branches[0].Primary.Labels["depth"] != 6 {
		t.Fatalf("Recursive TreeNode deep unmarshal mismatch: %+v", gotTree)
	}
	if gotTree.Children[1].Primary == nil {
		t.Fatalf("Expected empty non-nil *TreeNode sub-message to unmarshal as non-nil pointer")
	}
	blindTree, err := DecodeBlind(wireTree)
	if err != nil {
		t.Fatalf("DecodeBlind on recursive TreeNode failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "nested_recursive_tree_6_levels",
		Category:      "J_DeepNestedMessages",
		Description:   "6-level self-referential TreeNode with *TreeNode, []TreeNode, []*TreeNode, and empty sub-messages",
		Schema:        "TreeNode",
		WireHex:       hex.EncodeToString(wireTree),
		WireByteLen:   len(wireTree),
		PresentFields: inspectPresentFields(wireTree),
		ExpectedBlind: blindTree,
	})

	// J2: 3-Level Nested WireSubMsgArr inside WireSubMsgArr (Cluster -> []Rack -> []Server -> []NIC)
	// Verified both via Table-Driven Marshal AND manual Encoder (testing Encoder.arrStack)
	cluster := &NestedCluster{
		ClusterName: "eu-fra-prod-01",
		Epoch:       1700000001,
		Racks: []NestedRack{
			{
				RackID: 101,
				Zone:   "az-1",
				Servers: []NestedServer{
					{
						ServerID: 1,
						Hostname: "srv-01.az1",
						NICs: []NestedNIC{
							{IfIndex: 1, MAC: "00:11:22:33:44:55", IPs: []uint32{0x0A000001, 0x0A000002}},
							{IfIndex: 2, MAC: "00:11:22:33:44:56", IPs: []uint32{0x0A000101}},
						},
					},
					{
						ServerID: 2,
						Hostname: "srv-02.az1-no-nics",
						NICs:     nil,
					},
				},
			},
			{
				RackID: 202,
				Zone:   "az-2",
				Servers: []NestedServer{
					{
						ServerID: 3,
						Hostname: "srv-01.az2",
						NICs: []NestedNIC{
							{IfIndex: 10, MAC: "aa:bb:cc:dd:ee:ff", IPs: []uint32{0xC0A80101}},
						},
					},
				},
			},
		},
	}

	wireClusterTable, err := Marshal(cluster)
	if err != nil {
		t.Fatalf("Marshal NestedCluster failed: %v", err)
	}

	// Encode the exact same 3-level nested WireSubMsgArr using Encoder to verify Encoder.arrStack!
	enc := NewEncoder(512)
	enc.WriteString(1, cluster.ClusterName)
	enc.BeginSubMsgArr(2) // Racks[]
	for _, r := range cluster.Racks {
		enc.BeginSubMsgElem()
		enc.WriteUint(1, uint64(r.RackID))
		enc.WriteString(2, r.Zone)
		enc.BeginSubMsgArr(3) // Servers[]
		for _, s := range r.Servers {
			enc.BeginSubMsgElem()
			enc.WriteUint(1, uint64(s.ServerID))
			enc.WriteString(2, s.Hostname)
			enc.BeginSubMsgArr(3) // NICs[]
			for _, nic := range s.NICs {
				enc.BeginSubMsgElem()
				enc.WriteUint(1, uint64(nic.IfIndex))
				enc.WriteString(2, nic.MAC)
				enc.WriteUint32Arr(3, nic.IPs)
				enc.EndSubMsgElem()
			}
			enc.EndSubMsgArr()
			enc.EndSubMsgElem()
		}
		enc.EndSubMsgArr()
		enc.EndSubMsgElem()
	}
	enc.EndSubMsgArr()
	enc.WriteUint(3, cluster.Epoch)
	wireClusterEnc := append([]byte(nil), enc.Finish()...)

	if !bytes.Equal(wireClusterTable, wireClusterEnc) {
		t.Fatalf("3-level nested WireSubMsgArr mismatch between Table Marshal (%d B) and Encoder (%d B)",
			len(wireClusterTable), len(wireClusterEnc))
	}

	var gotCluster NestedCluster
	if err := Unmarshal(wireClusterTable, &gotCluster); err != nil {
		t.Fatalf("Unmarshal NestedCluster failed: %v", err)
	}
	if !reflect.DeepEqual(&gotCluster, cluster) {
		t.Fatalf("NestedCluster round-trip mismatch:\ngot:  %+v\nwant: %+v", &gotCluster, cluster)
	}

	// Verify 3-hop random access: Cluster -> Rack[1] -> Server[0] -> NIC[0] -> MAC
	rack1Bytes, ok := ReadSubMsgArrElem(wireClusterTable, 2, 1)
	if !ok {
		t.Fatalf("ReadSubMsgArrElem(Rack[1]) failed")
	}
	srv0Bytes, ok := ReadSubMsgArrElem(rack1Bytes, 3, 0)
	if !ok {
		t.Fatalf("ReadSubMsgArrElem(Rack[1].Server[0]) failed")
	}
	nic0Bytes, ok := ReadSubMsgArrElem(srv0Bytes, 3, 0)
	if !ok {
		t.Fatalf("ReadSubMsgArrElem(Rack[1].Server[0].NIC[0]) failed")
	}
	if mac, ok := ReadString(nic0Bytes, 2); !ok || mac != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("3-hop nested WireSubMsgArr lookup got %q, want aa:bb:cc:dd:ee:ff", mac)
	}

	blindCluster, err := DecodeBlind(wireClusterTable)
	if err != nil {
		t.Fatalf("DecodeBlind on NestedCluster failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "nested_3level_submsg_arr_cluster_rack_server_nic",
		Category:      "J_DeepNestedMessages",
		Description:   "3-level nested WireSubMsgArr inside WireSubMsgArr (Cluster -> []Rack -> []Server -> []NIC)",
		Schema:        "NestedCluster",
		WireHex:       hex.EncodeToString(wireClusterTable),
		WireByteLen:   len(wireClusterTable),
		PresentFields: inspectPresentFields(wireClusterTable),
		ExpectedBlind: blindCluster,
	})

	// J3: Mixed Small (<128B), Large (>=256B), and Empty (0B) Sub-Messages inside WireSubMsgArr
	largeLabel := string(bytes.Repeat([]byte{'L'}, 260))
	smallLabel := "tiny-elem"
	mixedArrMsg := &TestAllTypes{
		F1Uint32: 999,
		F8SubMsg: &AllTypesSubMsg{}, // explicitly non-nil but 0-field empty sub-message (encodes as 0-byte body)
		F11SubMsgArr: []AllTypesSubMsg{
			{}, // Element 0: completely empty 0-field sub-message (0 bytes)
			{ID: 1, Label: smallLabel, Flag: true, Score: -1}, // Element 1: <128B
			{ID: 2, Label: largeLabel, Flag: false, Score: 2}, // Element 2: >=256B
			{ID: 3, Label: smallLabel, Flag: true, Score: 3},  // Element 3: <128B after a >256B element
		},
	}
	out = append(out, verifyAllTypesAcrossEngines(
		t,
		"nested_mixed_sizes_and_empty_submsgs",
		"J_DeepNestedMessages",
		"WireSubMsgArr mixing 0-field empty sub-message (0B), small sub-message, and large >=256B sub-message",
		mixedArrMsg,
	))

	// J4: MaxNestingDepth Boundary (Depth 30 valid vs Depth 35 rejected)
	{
		// Build a 30-level deep linked list of TreeNodes (within MaxNestingDepth = 32)
		var deep30 *TreeNode
		for d := 30; d >= 1; d-- {
			deep30 = &TreeNode{
				ID:      uint32(d),
				Name:    "depth-node",
				Primary: deep30,
			}
		}
		wire30, err := Marshal(deep30)
		if err != nil {
			t.Fatalf("Marshal 30-level deep TreeNode failed: %v", err)
		}
		var got30 TreeNode
		if err := Unmarshal(wire30, &got30); err != nil {
			t.Fatalf("Unmarshal 30-level deep TreeNode (<= MaxNestingDepth) failed: %v", err)
		}
		if _, err := DecodeBlind(wire30); err != nil {
			t.Fatalf("DecodeBlind 30-level deep TreeNode (<= MaxNestingDepth) failed: %v", err)
		}
	}

	return out
}

func buildConcatAndOutOfOrderVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector

	// K1: Concatenating two TestAllTypes packets (append(wireA, wireB...)) with out-of-order fields in wireB:
	//   - Scalars: wireB overrides msgA ("last write wins"), msgA-only scalars are preserved
	//   - SubMsg (F8SubMsg): wireB's partial F8SubMsg (ID=2, Score=-20) merges onto msgA.F8SubMsg (preserving Label="sub-label-from-A" and Flag=true!)
	//   - Repeated (F9StringArr, F10Uint32Arr, F11SubMsgArr): wireB elements append onto msgA elements
	//   - Map (F12MapStrUint): wireB keys override/merge onto msgA keys
	msgA := &TestAllTypes{
		F1Uint32:     100,
		F2Uint64:     200,
		F3Sint32:     -30,
		F6String:     "initial-string",
		F8SubMsg:     &AllTypesSubMsg{ID: 1, Label: "sub-label-from-A", Flag: true, Score: -10},
		F9StringArr:  []string{"a1", "a2"},
		F10Uint32Arr: []uint32{10, 20},
		F11SubMsgArr: []AllTypesSubMsg{
			{ID: 101, Label: "arr-elem-0", Flag: true, Score: 1000},
		},
		F12MapStrUint: map[string]uint64{
			"keep_from_a": 111,
			"override_me": 222,
		},
		F14Float64:     2.5,
		F20OverflowStr: "overflow-from-A",
	}
	wireA, err := MarshalDeterministic(msgA)
	if err != nil {
		t.Fatalf("MarshalDeterministic(msgA) failed: %v", err)
	}

	// Build wireB as a partial update message with fields in arbitrary (non-ascending) order:
	encB := NewEncoder(256)
	encB.WriteFloat32(13, 1.25)
	encB.WriteMapStringUintDeterministic(12, map[string]uint64{
		"override_me": 999,
		"new_from_b":  333,
	})
	encB.BeginSubMsgArr(11)
	encB.BeginSubMsgElem()
	encB.WriteUint(1, 202)
	encB.WriteString(2, "arr-elem-1")
	encB.WriteBool(3, false)
	encB.WriteInt(4, 2000)
	encB.EndSubMsgElem()
	encB.EndSubMsgArr()
	encB.WriteUint32Arr(10, []uint32{30, 40})
	encB.WriteStringArr(9, []string{"b1", "b2"})
	// Partial nested SubMsg (#8): only overrides ID (1 -> 2) and Score (-10 -> -20), preserving Label and Flag from msgA!
	encB.BeginSubMsg(8)
	encB.WriteInt(4, -20)
	encB.WriteUint(1, 2)
	encB.EndSubMsg()
	encB.WriteString(6, "overridden-by-B")
	encB.WriteBool(5, true)
	encB.WriteInt(4, -400)
	encB.WriteUint(1, 999)
	wireB := append([]byte(nil), encB.Finish()...)

	wantMerged := &TestAllTypes{
		F1Uint32:     999,
		F2Uint64:     200,
		F3Sint32:     -30,
		F4Sint64:     -400,
		F5Bool:       true,
		F6String:     "overridden-by-B",
		F8SubMsg:     &AllTypesSubMsg{ID: 2, Label: "sub-label-from-A", Flag: true, Score: -20},
		F9StringArr:  []string{"a1", "a2", "b1", "b2"},
		F10Uint32Arr: []uint32{10, 20, 30, 40},
		F11SubMsgArr: []AllTypesSubMsg{
			{ID: 101, Label: "arr-elem-0", Flag: true, Score: 1000},
			{ID: 202, Label: "arr-elem-1", Flag: false, Score: 2000},
		},
		F12MapStrUint: map[string]uint64{
			"keep_from_a": 111,
			"override_me": 999,
			"new_from_b":  333,
		},
		F13Float32:     1.25,
		F14Float64:     2.5,
		F20OverflowStr: "overflow-from-A",
	}

	wireConcat := append(append([]byte(nil), wireA...), wireB...)

	// 1. Verify Table-Driven Safe Unmarshal on concatenated bytes
	var gotSafe TestAllTypes
	if err := Unmarshal(wireConcat, &gotSafe); err != nil {
		t.Fatalf("Unmarshal(wireConcat) failed: %v", err)
	}
	assertAllTypesEqual(t, "concat_test_all_types/Safe", &gotSafe, wantMerged)

	// 2. Verify Table-Driven Zero-Copy Unmarshal on concatenated bytes
	var gotZC TestAllTypes
	if err := UnmarshalZeroCopy(wireConcat, &gotZC); err != nil {
		t.Fatalf("UnmarshalZeroCopy(wireConcat) failed: %v", err)
	}
	assertAllTypesEqual(t, "concat_test_all_types/ZeroCopy", &gotZC, wantMerged)

	// 3. Verify Header-Hop Readers on concatenated bytes (last-write-wins + array/map merge)
	if u1, ok := ReadUint(wireConcat, 1); !ok || uint32(u1) != 999 {
		t.Fatalf("ReadUint(1) on concat = (%d, %v), want 999", u1, ok)
	}
	if u2, ok := ReadUint(wireConcat, 2); !ok || u2 != 200 {
		t.Fatalf("ReadUint(2) on concat = (%d, %v), want 200", u2, ok)
	}
	if s6, ok := ReadString(wireConcat, 6); !ok || s6 != "overridden-by-B" {
		t.Fatalf("ReadString(6) on concat = (%q, %v), want overridden-by-B", s6, ok)
	}
	if sa9, ok := ReadStringArr(wireConcat, 9); !ok || !reflect.DeepEqual(sa9, wantMerged.F9StringArr) {
		t.Fatalf("ReadStringArr(9) on concat = %v, want %v", sa9, wantMerged.F9StringArr)
	}
	if ua10, ok := ReadUint32Arr(wireConcat, 10); !ok || !reflect.DeepEqual(ua10, wantMerged.F10Uint32Arr) {
		t.Fatalf("ReadUint32Arr(10) on concat = %v, want %v", ua10, wantMerged.F10Uint32Arr)
	}
	if n11 := SubMsgArrLen(wireConcat, 11); n11 != 2 {
		t.Fatalf("SubMsgArrLen(11) on concat = %d, want 2", n11)
	}
	if lbl1, ok := ReadArrNestedStringZeroCopy(wireConcat, 11, 1, 2); !ok || lbl1 != "arr-elem-1" {
		t.Fatalf("ReadArrNestedStringZeroCopy(11, 1, 2) on concat = (%q, %v), want arr-elem-1", lbl1, ok)
	}
	for k, wantV := range wantMerged.F12MapStrUint {
		if gotV, ok := LookupMapStringUint(wireConcat, 12, k); !ok || gotV != wantV {
			t.Fatalf("LookupMapStringUint(12, %q) on concat = (%d, %v), want %d", k, gotV, ok, wantV)
		}
	}
	subConcat, ok := ReadSubMsg(wireConcat, 8)
	if !ok {
		t.Fatalf("ReadSubMsg(8) on concat failed")
	}
	if subID, ok := ReadUint(subConcat, 1); !ok || uint32(subID) != wantMerged.F8SubMsg.ID {
		t.Fatalf("ReadSubMsg(8).ID on concat = (%d, %v), want %d", subID, ok, wantMerged.F8SubMsg.ID)
	}
	if subLbl, ok := ReadString(subConcat, 2); !ok || subLbl != wantMerged.F8SubMsg.Label {
		t.Fatalf("ReadSubMsg(8).Label on concat = (%q, %v), want %q", subLbl, ok, wantMerged.F8SubMsg.Label)
	}
	if subFlag, ok := ReadBool(subConcat, 3); !ok || subFlag != wantMerged.F8SubMsg.Flag {
		t.Fatalf("ReadSubMsg(8).Flag on concat = (%v, %v), want %v", subFlag, ok, wantMerged.F8SubMsg.Flag)
	}
	if subScore, ok := ReadInt(subConcat, 4); !ok || subScore != wantMerged.F8SubMsg.Score {
		t.Fatalf("ReadSubMsg(8).Score on concat = (%d, %v), want %d", subScore, ok, wantMerged.F8SubMsg.Score)
	}
	var opConcatView pb.OpaqueTestAllTypes
	if err := opConcatView.Unmarshal(wireConcat); err != nil {
		t.Fatalf("OpaqueTestAllTypes.Unmarshal(wireConcat) failed: %v", err)
	}
	if opConcatView.GetF8SubMsg().GetId() != wantMerged.F8SubMsg.ID ||
		opConcatView.GetF8SubMsg().GetLabel() != wantMerged.F8SubMsg.Label ||
		opConcatView.GetF8SubMsg().GetFlag() != wantMerged.F8SubMsg.Flag ||
		opConcatView.GetF8SubMsg().GetScore() != wantMerged.F8SubMsg.Score {
		t.Fatalf("OpaqueTestAllTypes.GetF8SubMsg() on concat did not merge across segments")
	}

	// 4. Verify DecodeBlind on concatenated bytes
	blindConcat, err := DecodeBlind(wireConcat)
	if err != nil {
		t.Fatalf("DecodeBlind(wireConcat) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "concat_two_messages_full_merge",
		Category:      "K_ConcatenationAndOutOfOrder",
		Description:   "Raw byte concatenation append(msgA, msgB...) verifying last-write-wins scalars and merged arrays/maps/sub-messages",
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(wireConcat),
		WireByteLen:   len(wireConcat),
		PresentFields: inspectPresentFields(wireConcat),
		ExpectedBlind: blindConcat,
	})

	// K2: Concatenating two self-describing (Field #0) messages and decoding via DecodeBlind
	encA := NewEncoder(128)
	encA.WriteRaw((&SchemaMeta{Fields: map[uint32]string{1: "asn", 2: "router_id"}}).AppendField0(nil, true))
	encA.WriteUint(1, 64500)
	encA.WriteString(2, "old-rtr")
	sdA := append([]byte(nil), encA.Finish()...)

	encB.Reset()
	encB.WriteRaw((&SchemaMeta{Fields: map[uint32]string{2: "router_id", 11: "sequence"}}).AppendField0(nil, true))
	encB.WriteString(2, "new-rtr")
	encB.WriteUint(11, 42)
	sdB := append([]byte(nil), encB.Finish()...)

	sdConcat := append(sdA, sdB...)
	blindSDConcat, err := DecodeBlind(sdConcat)
	if err != nil {
		t.Fatalf("DecodeBlind on concatenated Field #0 packets failed: %v", err)
	}
	if blindSDConcat["asn"] != uint64(64500) || blindSDConcat["router_id"] != "new-rtr" || blindSDConcat["sequence"] != uint64(42) {
		t.Fatalf("DecodeBlind on concatenated Field #0 mismatch: %+v", blindSDConcat)
	}
	out = append(out, ConformanceVector{
		Name:          "concat_two_self_describing_field0_messages",
		Category:      "K_ConcatenationAndOutOfOrder",
		Description:   "Concatenation of two self-describing Field #0 packets where their SchemaMeta blocks merge recursively",
		Schema:        "SelfDescribingConcat",
		WireHex:       hex.EncodeToString(sdConcat),
		WireByteLen:   len(sdConcat),
		PresentFields: inspectPresentFields(sdConcat),
		ExpectedBlind: blindSDConcat,
	})

	// K3: Append-Only Fast Mutation on PeerUpdate (appending a new Sequence #11 tag+value at the end of a full PeerUpdate packet)
	sample := SamplePeerUpdate()
	basePkt := EncodePeerOmniBufDirect(nil, &sample)
	mutatedPkt := append([]byte(nil), basePkt...)
	mutatedPkt = appendTag(mutatedPkt, FieldPeerSequence, WireUint)
	mutatedPkt = AppendVarint(mutatedPkt, 7777777)

	var directDec PeerUpdate
	if err := DecodePeerOmniBufInto(mutatedPkt, &directDec, false); err != nil {
		t.Fatalf("DecodePeerOmniBufInto(mutatedPkt) failed: %v", err)
	}
	if directDec.Sequence != 7777777 || directDec.Location.City != "Frankfurt" {
		t.Fatalf("Direct decode of append-mutated PeerUpdate mismatch: %+v", directDec)
	}
	var pbDec pb.PeerUpdate
	if err := pbDec.UnmarshalOmniBuf(mutatedPkt, false); err != nil {
		t.Fatalf("Plugin UnmarshalOmniBuf(mutatedPkt) failed: %v", err)
	}
	if pbDec.Sequence != 7777777 || pbDec.Location.City != "Frankfurt" {
		t.Fatalf("Plugin decode of append-mutated PeerUpdate mismatch: %+v", &pbDec)
	}
	if seq, ok := ReadUint(mutatedPkt, FieldPeerSequence); !ok || seq != 7777777 {
		t.Fatalf("ReadUint on append-mutated PeerUpdate = (%d, %v), want 7777777", seq, ok)
	}

	return out
}

func buildSelectiveSpliceVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector

	// L1: Grow middle fields across Prefix-Varint byte-width boundaries via OpaquePeerUpdate wire splicing
	//   - Field #1 (ASN): 1B varint (7) -> 4B varint (1_000_000)
	//   - Field #2 (RouterID): 19B string (1B len prefix) -> 300B string (2B len prefix)
	//   - Field #4 (UptimeSec): 4B varint (864000) -> 9B varint (math.MaxUint64)
	//   - Field #11 (Sequence): incremented by 1
	orig := SamplePeerUpdate()
	orig.ASN = 7
	basePkt := EncodePeerOmniBufDirect(nil, &orig)
	longRouter := strings.Repeat("edge-rtr-fra01-", 20)

	var op pb.OpaquePeerUpdate
	if err := op.Unmarshal(basePkt); err != nil {
		t.Fatalf("OpaquePeerUpdate.Unmarshal(basePkt) failed: %v", err)
	}
	op.SetAsn(1_000_000)
	op.SetRouterId(longRouter)
	op.SetUptimeSec(math.MaxUint64)
	op.SetSequence(orig.Sequence + 1)
	grownSpliced := op.MarshalAppend(nil)

	wantGrown := orig
	wantGrown.ASN = 1_000_000
	wantGrown.RouterID = longRouter
	wantGrown.UptimeSec = math.MaxUint64
	wantGrown.Sequence = orig.Sequence + 1
	wantGrownBytes := EncodePeerOmniBufDirect(nil, &wantGrown)

	if !bytes.Equal(grownSpliced, wantGrownBytes) {
		t.Fatalf("OpaqueSpliceGrow bytes mismatch with full encode:\ngot  (%dB): %x\nwant (%dB): %x",
			len(grownSpliced), grownSpliced, len(wantGrownBytes), wantGrownBytes)
	}

	blindGrown, err := DecodeBlind(grownSpliced)
	if err != nil {
		t.Fatalf("DecodeBlind(grownSpliced) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "peer_update_splice_grow_middle_fields",
		Category:      "L_SelectiveFieldSplice",
		Description:   "OpaquePeerUpdate wire splice growing middle fields (ASN 1B->4B, RouterID 19B->300B across 1B->2B len boundary, UptimeSec 4B->9B) and shifting all subsequent fields",
		Schema:        "PeerUpdate",
		WireHex:       hex.EncodeToString(grownSpliced),
		WireByteLen:   len(grownSpliced),
		PresentFields: inspectPresentFields(grownSpliced),
		ExpectedBlind: blindGrown,
	})

	// L2: Shrink those middle fields back down via OpaquePeerUpdate wire splicing
	//   - Field #1 (ASN): 4B varint -> 1B varint (1)
	//   - Field #2 (RouterID): 300B string (2B len prefix) -> 1B string ("r", 1B len prefix)
	//   - Field #4 (UptimeSec): 9B varint -> 1B varint (5)
	var opGrown pb.OpaquePeerUpdate
	if err := opGrown.Unmarshal(grownSpliced); err != nil {
		t.Fatalf("OpaquePeerUpdate.Unmarshal(grownSpliced) failed: %v", err)
	}
	opGrown.SetAsn(1)
	opGrown.SetRouterId("r")
	opGrown.SetUptimeSec(5)
	shrunkSpliced := opGrown.MarshalAppend(nil)

	wantShrunk := wantGrown
	wantShrunk.ASN = 1
	wantShrunk.RouterID = "r"
	wantShrunk.UptimeSec = 5
	wantShrunkBytes := EncodePeerOmniBufDirect(nil, &wantShrunk)

	if !bytes.Equal(shrunkSpliced, wantShrunkBytes) {
		t.Fatalf("OpaqueSpliceShrink bytes mismatch with full encode:\ngot  (%dB): %x\nwant (%dB): %x",
			len(shrunkSpliced), shrunkSpliced, len(wantShrunkBytes), wantShrunkBytes)
	}

	blindShrunk, err := DecodeBlind(shrunkSpliced)
	if err != nil {
		t.Fatalf("DecodeBlind(shrunkSpliced) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "peer_update_splice_shrink_middle_fields",
		Category:      "L_SelectiveFieldSplice",
		Description:   "OpaquePeerUpdate wire splice shrinking middle fields (ASN 4B->1B, RouterID 300B->1B across 2B->1B len boundary, UptimeSec 9B->1B) and shifting subsequent fields left",
		Schema:        "PeerUpdate",
		WireHex:       hex.EncodeToString(shrunkSpliced),
		WireByteLen:   len(shrunkSpliced),
		PresentFields: inspectPresentFields(shrunkSpliced),
		ExpectedBlind: blindShrunk,
	})

	// L3: Grow EVERY field type in TestAllTypes across varint & container length boundaries via OpaqueTestAllTypes
	compactAll := &pb.TestAllTypes{
		F1Uint32:     1,
		F2Uint64:     2,
		F3Sint32:     -1,
		F4Sint64:     -2,
		F5Bool:       false,
		F6String:     "hi",
		F7Bytes:      []byte{0x01, 0x02},
		F8SubMsg:     &pb.AllTypesSubMsg{Id: 1, Label: "a", Flag: false, Score: -1},
		F9StringArr:  []string{"s0"},
		F10Uint32Arr: []uint32{1},
		F11SubMsgArr: []*pb.AllTypesSubMsg{
			{Id: 1, Label: "e0", Flag: true, Score: 1},
		},
		F12MapStrUint:  map[string]uint64{"k": 1},
		F13Float32:     0.5,
		F14Float64:     1.5,
		F15Fixed32:     10,
		F16Fixed64:     20,
		F20OverflowStr: "tail",
	}
	compactAllBytes := compactAll.MarshalOmniBufAppend(nil)

	var opAll pb.OpaqueTestAllTypes
	if err := opAll.Unmarshal(compactAllBytes); err != nil {
		t.Fatalf("OpaqueTestAllTypes.Unmarshal(compactAllBytes) failed: %v", err)
	}
	// Mutate & grow every variable-width field while Leaving F13..F16 untouched to verify right-shift + trailing F20 grow
	opAll.SetF1Uint32(1_000_000)
	opAll.SetF2Uint64(math.MaxUint64)
	opAll.SetF3Sint32(-1_000_000)
	opAll.SetF4Sint64(math.MinInt64)
	opAll.SetF5Bool(true)
	opAll.SetF6String(strings.Repeat("grown-str-", 30))
	opAll.SetF7Bytes(bytes.Repeat([]byte{0xab, 0xcd}, 130))
	opAll.SetF8SubMsg(&pb.AllTypesSubMsg{
		Id:    888888,
		Label: strings.Repeat("sub-grown-", 20),
		Flag:  true,
		Score: -999999999,
	})
	opAll.SetF9StringArr([]string{"arr-grow-1", "arr-grow-2", strings.Repeat("arr-grow-3-", 15)})
	opAll.SetF10Uint32Arr([]uint32{100000, 200000, 300000, 400000, 500000})
	opAll.SetF11SubMsgArr([]*pb.AllTypesSubMsg{
		{Id: 100001, Label: strings.Repeat("elem0-", 25), Flag: true, Score: -500000},
		{Id: 100002, Label: "elem1-grown", Flag: false, Score: 500000},
	})
	opAll.SetF12MapStrUint(map[string]uint64{
		"k1":          1000000,
		"k2":          math.MaxUint64,
		"k3_long_key": 424242,
	})
	opAll.SetF20OverflowStr(strings.Repeat("overflow20-", 20))
	allGrownBytes := opAll.MarshalAppend(nil)

	if len(allGrownBytes) <= len(compactAllBytes) {
		t.Fatalf("expected allGrownBytes (%dB) > compactAllBytes (%dB)", len(allGrownBytes), len(compactAllBytes))
	}
	blindAllGrown, err := DecodeBlind(allGrownBytes)
	if err != nil {
		t.Fatalf("DecodeBlind(allGrownBytes) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "test_all_types_splice_grow_every_type",
		Category:      "L_SelectiveFieldSplice",
		Description:   "OpaqueTestAllTypes wire splice growing every variable-width type (uint32, uint64, sint32, sint64, bool, string, bytes, SubMsg, []string, []uint32, []SubMsg, map, and field #20) while shifting untouched fixed/float fields right",
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(allGrownBytes),
		WireByteLen:   len(allGrownBytes),
		PresentFields: inspectPresentFields(allGrownBytes),
		ExpectedBlind: blindAllGrown,
	})

	// L4: Shrink EVERY field type in TestAllTypes back down to compact 1-byte / 1-element encodings
	var opAllGrown pb.OpaqueTestAllTypes
	if err := opAllGrown.Unmarshal(allGrownBytes); err != nil {
		t.Fatalf("OpaqueTestAllTypes.Unmarshal(allGrownBytes) failed: %v", err)
	}
	opAllGrown.SetF1Uint32(1)
	opAllGrown.SetF2Uint64(2)
	opAllGrown.SetF3Sint32(-1)
	opAllGrown.SetF4Sint64(-2)
	opAllGrown.SetF5Bool(false)
	opAllGrown.SetF6String("hi")
	opAllGrown.SetF7Bytes([]byte{0x01, 0x02})
	opAllGrown.SetF8SubMsg(&pb.AllTypesSubMsg{Id: 1, Label: "a", Flag: false, Score: -1})
	opAllGrown.SetF9StringArr([]string{"s0"})
	opAllGrown.SetF10Uint32Arr([]uint32{1})
	opAllGrown.SetF11SubMsgArr([]*pb.AllTypesSubMsg{
		{Id: 1, Label: "e0", Flag: true, Score: 1},
	})
	opAllGrown.SetF12MapStrUint(map[string]uint64{"k": 1})
	opAllGrown.SetF20OverflowStr("tail")
	allShrunkBytes := opAllGrown.MarshalAppend(nil)

	if !bytes.Equal(allShrunkBytes, compactAllBytes) {
		t.Fatalf("OpaqueTestAllTypes shrink back to compactAllBytes mismatch:\ngot  (%dB): %x\nwant (%dB): %x",
			len(allShrunkBytes), allShrunkBytes, len(compactAllBytes), compactAllBytes)
	}
	blindAllShrunk, err := DecodeBlind(allShrunkBytes)
	if err != nil {
		t.Fatalf("DecodeBlind(allShrunkBytes) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "test_all_types_splice_shrink_every_type",
		Category:      "L_SelectiveFieldSplice",
		Description:   "OpaqueTestAllTypes wire splice shrinking every variable-width type (uint32, uint64, sint32, sint64, bool, string, bytes, SubMsg, []string, []uint32, []SubMsg, map, and field #20) and shifting untouched fixed/float fields left",
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(allShrunkBytes),
		WireByteLen:   len(allShrunkBytes),
		PresentFields: inspectPresentFields(allShrunkBytes),
		ExpectedBlind: blindAllShrunk,
	})

	// L5: Weird edge-case: Splicing a packet produced by raw concatenation (append(pktA, pktB...))
	// where duplicate occurrences of F6String, F9StringArr, and F12MapStrUint exist in raw.
	// Mutating F6String (shrinking it to "x") and F9StringArr (replacing both array segments with ["replaced"])
	// deduplicates the dirty fields while leaving untouched concatenated F10Uint32Arr ([1, 2] + [3, 4]) to merge!
	partA, err := MarshalDeterministic(&TestAllTypes{
		F1Uint32:      500000,
		F6String:      strings.Repeat("duplicate-seg-a-", 12),
		F9StringArr:   []string{"old-a1", "old-a2"},
		F10Uint32Arr:  []uint32{1, 2},
		F12MapStrUint: map[string]uint64{"a": 10},
	})
	if err != nil {
		t.Fatalf("MarshalDeterministic(partA) failed: %v", err)
	}
	partB, err := MarshalDeterministic(&TestAllTypes{
		F6String:       strings.Repeat("duplicate-seg-b-", 15),
		F9StringArr:    []string{"old-b1", "old-b2"},
		F10Uint32Arr:   []uint32{3, 4},
		F12MapStrUint:  map[string]uint64{"b": 20},
		F20OverflowStr: "from-part-b",
	})
	if err != nil {
		t.Fatalf("MarshalDeterministic(partB) failed: %v", err)
	}
	concatRaw := append(append([]byte(nil), partA...), partB...)

	var opConcat pb.OpaqueTestAllTypes
	_ = opConcat.Unmarshal(concatRaw)
	opConcat.SetF1Uint32(7)                     // shrink 4B -> 1B
	opConcat.SetF6String("x")                   // shrink & deduplicate two >190B string occurrences -> single 1B "x"
	opConcat.SetF9StringArr([]string{"single"}) // replace two array segments with single 1-element array
	opConcat.SetF15Fixed32(42)                  // newly added field not present in partA or partB
	splicedConcat := opConcat.MarshalAppend(nil)

	var gotConcat TestAllTypes
	if err := Unmarshal(splicedConcat, &gotConcat); err != nil {
		t.Fatalf("Unmarshal(splicedConcat) failed: %v", err)
	}
	if gotConcat.F1Uint32 != 7 ||
		gotConcat.F6String != "x" ||
		!reflect.DeepEqual(gotConcat.F9StringArr, []string{"single"}) ||
		!reflect.DeepEqual(gotConcat.F10Uint32Arr, []uint32{1, 2, 3, 4}) ||
		!reflect.DeepEqual(gotConcat.F12MapStrUint, map[string]uint64{"a": 10, "b": 20}) ||
		gotConcat.F15Fixed32 != 42 ||
		gotConcat.F20OverflowStr != "from-part-b" {
		t.Fatalf("splicedConcat mismatch: %+v", gotConcat)
	}
	blindSplicedConcat, err := DecodeBlind(splicedConcat)
	if err != nil {
		t.Fatalf("DecodeBlind(splicedConcat) failed: %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "test_all_types_splice_concat_dedup_and_new_field",
		Category:      "L_SelectiveFieldSplice",
		Description:   "Splicing a concatenated packet (append(partA, partB)): deduplicates & shrinks dirty F6String and F9StringArr, preserves untouched multi-segment F10Uint32Arr and F12MapStrUint merge, and appends newly set F15Fixed32",
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(splicedConcat),
		WireByteLen:   len(splicedConcat),
		PresentFields: inspectPresentFields(splicedConcat),
		ExpectedBlind: blindSplicedConcat,
	})

	return out
}

// ============================================================================
// 3. Schema Evolution & Unknown Field Skipping Conformance (V2 -> V1)
// ============================================================================

type LocationV2 struct {
	Region     string  `protobuf:"bytes,1,opt,name=region,proto3"`
	Datacenter string  `protobuf:"bytes,2,opt,name=datacenter,proto3"`
	City       string  `protobuf:"bytes,3,opt,name=city,proto3"`
	Rack       uint32  `protobuf:"varint,4,opt,name=rack,proto3"`
	Latitude   float32 `protobuf:"fixed32,5,opt,name=latitude,proto3"`
	Longitude  float32 `protobuf:"fixed32,6,opt,name=longitude,proto3"`
	// V2 additions inside nested sub-message:
	BuildingCode  string  `protobuf:"bytes,7,opt,name=building_code,proto3"`
	PowerUsageKW  float64 `protobuf:"fixed64,8,opt,name=power_usage_kw,proto3"`
	LiquidCooling bool    `protobuf:"varint,9,opt,name=liquid_cooling,proto3"`
}

type NeighborV2 struct {
	PeerASN     uint32 `protobuf:"varint,1,opt,name=peer_asn,proto3"`
	Router      string `protobuf:"bytes,2,opt,name=router,proto3"`
	LatencyUS   uint32 `protobuf:"varint,3,opt,name=latency_us,proto3"`
	Established bool   `protobuf:"varint,4,opt,name=established,proto3"`
	// V2 additions inside repeated WireSubMsgArr elements:
	SessionName string   `protobuf:"bytes,5,opt,name=session_name,proto3"`
	Communities []string `protobuf:"bytes,6,rep,name=communities,proto3"`
}

type PeerUpdateV2 struct {
	ASN       uint32       `protobuf:"varint,1,opt,name=asn,proto3"`
	RouterID  string       `protobuf:"bytes,2,opt,name=router_id,proto3"`
	Active    bool         `protobuf:"varint,3,opt,name=active,proto3"`
	UptimeSec uint64       `protobuf:"varint,4,opt,name=uptime_sec,proto3"`
	RssiDbm   int32        `protobuf:"zigzag32,5,opt,name=rssi_dbm,proto3"`
	CPULoad   float64      `protobuf:"fixed64,6,opt,name=cpu_load,proto3"`
	Tags      []string     `protobuf:"bytes,7,rep,name=tags,proto3"`
	Prefixes  []uint32     `protobuf:"varint,8,rep,packed,name=prefixes,proto3"`
	Location  LocationV2   `protobuf:"bytes,9,opt,name=location,proto3"`
	Neighbors []NeighborV2 `protobuf:"bytes,10,rep,name=neighbors,proto3"`
	Sequence  uint64       `protobuf:"varint,11,opt,name=sequence,proto3"`
	// V2 new indexed fields (#12..#14) + V2 overflow fields (#15, #16):
	FirmwareVer string            `protobuf:"bytes,12,opt,name=firmware_ver,proto3"`
	TempCelsius float32           `protobuf:"fixed32,13,opt,name=temp_celsius,proto3"`
	Counters    map[string]uint64 `protobuf:"bytes,14,rep,name=counters,proto3"`
	RawDiag     []byte            `protobuf:"bytes,15,opt,name=raw_diag,proto3"`
	ExtraNotes  []string          `protobuf:"bytes,16,rep,name=extra_notes,proto3"`
}

// Spec: §2 (#sec-2), §7 (#sec-7), §10 (#sec-10) -- forward/backward schema evolution and unknown-field skipping.
func TestSchemaEvolutionUnknownFieldsConformance(t *testing.T) {
	v2 := &PeerUpdateV2{
		ASN:       64512,
		RouterID:  "edge-rtr-fra01.core.backbone.net",
		Active:    true,
		UptimeSec: 1849203,
		RssiDbm:   -62,
		CPULoad:   0.42875,
		Tags:      []string{"tier1", "ebgp"},
		Prefixes:  []uint32{167772160, 172032000},
		Location: LocationV2{
			Region:        "eu-central-1",
			Datacenter:    "FRA-Equinix-FR5",
			City:          "Frankfurt",
			Rack:          42,
			Latitude:      50.1109,
			Longitude:     8.6821,
			BuildingCode:  "FR5-HALL-B",
			PowerUsageKW:  18.75,
			LiquidCooling: true,
		},
		Neighbors: []NeighborV2{
			{PeerASN: 3356, Router: "ae0.fra1.level3.net", LatencyUS: 850, Established: true, SessionName: "L3-PRIMARY", Communities: []string{"3356:100"}},
			{PeerASN: 1299, Router: "ffm-b5-link.telia.net", LatencyUS: 920, Established: false, SessionName: "TELIA-BACKUP", Communities: []string{"1299:200"}},
		},
		Sequence:    9876543210,
		FirmwareVer: "IOS-XR-24.4.1",
		TempCelsius: 48.5,
		Counters:    map[string]uint64{"rx_pkts": 1000000, "tx_pkts": 999999},
		RawDiag:     []byte{0xDE, 0xAD, 0xBE, 0xEF},
		ExtraNotes:  []string{"note-1", "note-2"},
	}

	wireV2, err := Marshal(v2)
	if err != nil {
		t.Fatalf("Marshal V2 failed: %v", err)
	}

	// 1. Unmarshal V2 packet into V1 *pb.PeerUpdate using Table-Driven Unmarshal
	var v1Table pb.PeerUpdate
	if err := Unmarshal(wireV2, &v1Table); err != nil {
		t.Fatalf("Table Unmarshal(V2 -> V1) failed: %v", err)
	}
	if v1Table.Asn != 64512 || v1Table.RouterId != v2.RouterID || v1Table.Location.City != "Frankfurt" ||
		len(v1Table.Neighbors) != 2 || v1Table.Neighbors[1].Router != "ffm-b5-link.telia.net" || v1Table.Sequence != 9876543210 {
		t.Fatalf("Table Unmarshal(V2 -> V1) corrupted V1 fields: %+v", &v1Table)
	}

	// 2. Unmarshal V2 packet into V1 *pb.PeerUpdate using Plugin-Generated UnmarshalOmniBuf
	var v1Plugin pb.PeerUpdate
	if err := v1Plugin.UnmarshalOmniBuf(wireV2, false); err != nil {
		t.Fatalf("Plugin UnmarshalOmniBuf(V2 -> V1) failed: %v", err)
	}
	if !proto.Equal(&v1Plugin, &v1Table) {
		t.Fatalf("Plugin vs Table V2->V1 mismatch:\nplugin: %+v\ntable:  %+v", &v1Plugin, &v1Table)
	}

	// 3. Opaque API on V2 packet using V1 OpaquePeerUpdate
	var v1Opaque pb.OpaquePeerUpdate
	if err := v1Opaque.Unmarshal(wireV2); err != nil {
		t.Fatalf("OpaquePeerUpdate.Unmarshal(V2) failed: %v", err)
	}
	if v1Opaque.GetLocation().GetCity() != "Frankfurt" ||
		v1Opaque.GetNeighbors(1).GetRouter() != "ffm-b5-link.telia.net" ||
		v1Opaque.GetSequence() != 9876543210 {
		t.Fatalf("OpaquePeerUpdate V1 getters failed on V2 packet")
	}

	// 4. Forward compatibility with WireExtended (15): an unknown future field (#99) encoded
	// with WireExtended ([ByteLen][ExtType (1B)][Payload...]) followed by an updated Sequence (#11)
	// MUST be skipped in O(1) time by existing decoders without error.
	var wireWithExt []byte
	wireWithExt = append(wireWithExt, wireV2...)
	wireWithExt = appendTag(wireWithExt, 99, WireExtended)
	wireWithExt = AppendVarint(wireWithExt, 5) // 1B ExtType + 4B future payload
	wireWithExt = append(wireWithExt, 0x42, 0xDE, 0xAD, 0xBE, 0xEF)
	wireWithExt = appendTag(wireWithExt, FieldPeerSequence, WireUint)
	wireWithExt = AppendVarint(wireWithExt, 123456789)

	var v1FromExt pb.PeerUpdate
	if err := Unmarshal(wireWithExt, &v1FromExt); err != nil {
		t.Fatalf("Unmarshal with unknown WireExtended field failed: %v", err)
	}
	if v1FromExt.Sequence != 123456789 || v1FromExt.RouterId != v2.RouterID {
		t.Fatalf("Unmarshal after skipping WireExtended field got Sequence=%d, want 123456789", v1FromExt.Sequence)
	}
	if seq, ok := ReadUint(wireWithExt, FieldPeerSequence); !ok || seq != 123456789 {
		t.Fatalf("ReadUint after skipping WireExtended field = (%d, %v), want 123456789", seq, ok)
	}

	// Verify all 1-byte ExtType codes (0x00..0xFF) with zero-byte extension payloads (ByteLen=1)
	// and inside unknown WireArray(WireExtended) / WireMap(WireString, WireExtended) containers
	// are accepted by schema-aware decoders and ValidateValue, while DecodeBlind accepts empty
	// WireArray(WireExtended) (count=0) and rejects non-empty WireExtended elements.
	for _, extType := range []byte{0x00, 0x01, 0x02, 0x04, 0x08, 0x10, 0x18, 0x80, 0xF8, 0xFF} {
		var pkt []byte
		pkt = appendTag(pkt, 99, WireExtended)
		pkt = AppendVarint(pkt, 1) // ByteLen = 1 (ExtType only, 0 payload bytes)
		pkt = append(pkt, extType)
		// Unknown WireArray(WireExtended) with 1 element of ByteLen=1
		pkt = appendTag(pkt, 100, WireArray)
		pkt = AppendVarint(pkt, 4) // ElemType(1B) + Count=1(1B) + ElemByteLen=1(1B) + ExtType(1B)
		pkt = append(pkt, WireExtended, 0x03, 0x03, extType)
		// Known trailing field
		pkt = appendTag(pkt, FieldPeerSequence, WireUint)
		pkt = AppendVarint(pkt, 777)

		var dstTable pb.PeerUpdate
		if err := Unmarshal(pkt, &dstTable); err != nil {
			t.Fatalf("table Unmarshal rejected valid WireExtended ExtType=0x%02x: %v", extType, err)
		}
		var dstPlugin pb.PeerUpdate
		if err := dstPlugin.UnmarshalOmniBuf(pkt, false); err != nil {
			t.Fatalf("plugin UnmarshalOmniBuf rejected valid WireExtended ExtType=0x%02x: %v", extType, err)
		}
		var dstReflect pb.PeerUpdate
		if err := Unmarshal(pkt, dstReflect.ProtoReflect()); err != nil {
			t.Fatalf("Unmarshal(protoreflect) rejected valid WireExtended ExtType=0x%02x: %v", extType, err)
		}
		if dstTable.Sequence != 777 || dstPlugin.Sequence != 777 || dstReflect.Sequence != 777 {
			t.Fatalf("trailing Sequence mismatch for ExtType=0x%02x", extType)
		}
		if _, err := DecodeBlind(pkt); err == nil {
			t.Fatalf("expected DecodeBlind to reject unknown ExtType=0x%02x", extType)
		}
	}

	// Empty WireArray(WireExtended) (count=0) is valid in DecodeBlind, matching empty WireMap(_, WireExtended).
	var emptyExtArr []byte
	emptyExtArr = appendTag(emptyExtArr, 1, WireArray)
	emptyExtArr = AppendVarint(emptyExtArr, 2)
	emptyExtArr = append(emptyExtArr, WireExtended, 0x01) // count = 0
	blindEmptyExt, err := DecodeBlind(emptyExtArr)
	if err != nil {
		t.Fatalf("DecodeBlind rejected empty WireArray(WireExtended): %v", err)
	}
	if s, ok := blindEmptyExt["field_1"].([]any); !ok || len(s) != 0 {
		t.Fatalf("DecodeBlind empty WireArray(WireExtended) = %T(%v), want empty []any", blindEmptyExt["field_1"], blindEmptyExt["field_1"])
	}
}

// ============================================================================
// 4. Negative / Malformed Wire Conformance Suite (Zero Panics Guaranteed)
// ============================================================================

func appendTag(b []byte, fieldNum uint16, wireType uint8) []byte {
	return AppendVarint(b, (uint64(fieldNum)<<4)|uint64(wireType))
}

func buildInvalidWireCases() []InvalidWireCase {
	// Programmatically construct complex malicious / adversarial byte streams
	// so their exact hex is exported into testdata/conformance_corpus.json:

	// 1. WireArray(WireUint) outer byteLen mismatch (outer byteLen=4 cuts off a 2-byte varint)
	var uintArrSizeMismatch []byte
	uintArrSizeMismatch = appendTag(uintArrSizeMismatch, 8, WireArray)            // Field #8 (Prefixes in PeerUpdate)
	uintArrSizeMismatch = AppendVarint(uintArrSizeMismatch, 4)                    // claims 4 bytes
	uintArrSizeMismatch = append(uintArrSizeMismatch, WireUint, 0x05, 0x02, 0x00) // count=2 (0x05), first varint is 2B (0x02 0x00), second element is missing!

	// 3. WireArray(WireString) inner string length exceeds outer byteLen
	var strArrInnerExceedsOuter []byte
	strArrInnerExceedsOuter = appendTag(strArrInnerExceedsOuter, 9, WireArray)
	strArrInnerExceedsOuter = AppendVarint(strArrInnerExceedsOuter, 4)                     // outer byteLen = 4
	strArrInnerExceedsOuter = append(strArrInnerExceedsOuter, WireString, 0x03, 0x15, 'a') // count=1 (0x03), inner string claims len 10 (0x15), only 1 byte follows!

	// 4. WireSubMsg outer byteLen exceeds packet
	var subMsgOuterExceedsPkt []byte
	subMsgOuterExceedsPkt = appendTag(subMsgOuterExceedsPkt, 9, WireSubMsg)
	subMsgOuterExceedsPkt = AppendVarint(subMsgOuterExceedsPkt, 50) // claims 50 bytes, only 2 follow
	subMsgOuterExceedsPkt = append(subMsgOuterExceedsPkt, 0x21, 0x03)

	// 5. WireSubMsg inner truncated field
	var subMsgInnerTruncated []byte
	subMsgInnerTruncated = appendTag(subMsgInnerTruncated, 8, WireSubMsg)
	subMsgInnerTruncated = AppendVarint(subMsgInnerTruncated, 2)    // 2-byte inner sub-message
	subMsgInnerTruncated = append(subMsgInnerTruncated, 0x21, 0x02) // Field #1 WireUint followed by 1B of a 2B varint!

	// 9. WireArray(WireSubMsg) element length exceeds array byteLen
	var subMsgArrElemExceeds []byte
	subMsgArrElemExceeds = appendTag(subMsgArrElemExceeds, 10, WireArray)
	subMsgArrElemExceeds = AppendVarint(subMsgArrElemExceeds, 5) // 5-byte array body
	subMsgArrElemExceeds = append(subMsgArrElemExceeds, WireSubMsg, 0x03)
	subMsgArrElemExceeds = AppendVarint(subMsgArrElemExceeds, 20) // Element 0 claims 20 bytes inside a 5-byte array!
	subMsgArrElemExceeds = append(subMsgArrElemExceeds, 0x21, 0x03)

	// 10. WireArray(WireSubMsg) element with truncated varint length
	var subMsgArrTruncatedElemLen []byte
	subMsgArrTruncatedElemLen = appendTag(subMsgArrTruncatedElemLen, 11, WireArray)
	subMsgArrTruncatedElemLen = AppendVarint(subMsgArrTruncatedElemLen, 3)                // 3-byte array body
	subMsgArrTruncatedElemLen = append(subMsgArrTruncatedElemLen, WireSubMsg, 0x03, 0x02) // count=1, 1 byte of a 2-byte element length varint!

	// 11. WireArray(WireSubMsg) element with corrupt inner sub-message (truncated varint inside element)
	var subMsgArrCorruptElem []byte
	subMsgArrCorruptElem = appendTag(subMsgArrCorruptElem, 11, WireArray)
	subMsgArrCorruptElem = AppendVarint(subMsgArrCorruptElem, 5) // 5-byte array body
	subMsgArrCorruptElem = append(subMsgArrCorruptElem, WireSubMsg, 0x03)
	subMsgArrCorruptElem = AppendVarint(subMsgArrCorruptElem, 2)    // 2-byte element 0
	subMsgArrCorruptElem = append(subMsgArrCorruptElem, 0x21, 0x02) // Field #1 WireUint with truncated 2B varint!

	// 12. WireMap with entry count exceeding remaining bytes (OOM bomb protection)
	var mapOOMBomb []byte
	mapOOMBomb = appendTag(mapOOMBomb, 12, WireMap)
	mapOOMBomb = AppendVarint(mapOOMBomb, 4) // 4-byte map body
	mapOOMBomb = append(mapOOMBomb, WireString, WireUint)
	mapOOMBomb = AppendVarint(mapOOMBomb, 10000) // claims 10,000 entries in 2 bytes!

	// 13. WireMap with trailing garbage bytes after `count` entries
	var mapTrailingBytes []byte
	mapTrailingBytes = appendTag(mapTrailingBytes, 12, WireMap)
	// header(2B) + count=1 (1B) + entry 0 ("a": 1 -> 3B) + 2 trailing garbage bytes = 8 bytes
	mapTrailingBytes = AppendVarint(mapTrailingBytes, 8)
	mapTrailingBytes = append(mapTrailingBytes, WireString, WireUint)
	mapTrailingBytes = AppendVarint(mapTrailingBytes, 1)
	mapTrailingBytes = append(mapTrailingBytes, 0x03, 'a', 0x03, 0xFF, 0xFF)

	// 14. WireArray (ElemType=WireFixed32) with remaining bytes not divisible by 4
	var fixed32ArrUnaligned []byte
	fixed32ArrUnaligned = appendTag(fixed32ArrUnaligned, 1, WireArray)
	fixed32ArrUnaligned = AppendVarint(fixed32ArrUnaligned, 5) // 1B ElemType + 1B Count + 3B (not divisible by 4)
	fixed32ArrUnaligned = append(fixed32ArrUnaligned, WireFixed32, 0x03, 0x01, 0x02, 0x03)

	// 15. WireArray (ElemType=WireFixed64) with remaining bytes not divisible by 8
	var fixed64ArrUnaligned []byte
	fixed64ArrUnaligned = appendTag(fixed64ArrUnaligned, 1, WireArray)
	fixed64ArrUnaligned = AppendVarint(fixed64ArrUnaligned, 7) // 1B ElemType + 1B Count + 5B (not divisible by 8)
	fixed64ArrUnaligned = append(fixed64ArrUnaligned, WireFixed64, 0x03, 0x01, 0x02, 0x03, 0x04, 0x05)

	// 15b. WireExtended (15) with byteLen == 0 (missing 1B ExtType header)
	var extendedEmpty []byte
	extendedEmpty = appendTag(extendedEmpty, 1, WireExtended)
	extendedEmpty = AppendVarint(extendedEmpty, 0)

	// 16. Self-describing Field #0 (0x19) with corrupt fields map (wrong ValueType 0x00 instead of 0x0A)
	field0CorruptFieldsMap := []byte{
		(((0 << 4) | WireSubMsg) << 1) | 1, 0x0B, // Field #0 (WireSubMsg), len = 5
		(((2 << 4) | WireMap) << 1) | 1, 0x07, 0x00, 0x00, 0x01, // SchemaMeta Field #2 (WireMap), len=3, invalid (0x00, 0x00), count=0
	}

	// 17. Self-describing Field #0 (0x19) with truncated string inside children map
	field0CorruptChildrenMap := []byte{
		(((0 << 4) | WireSubMsg) << 1) | 1, 0x15, // Field #0 (WireSubMsg), len = 10
		(((3 << 4) | WireMap) << 1) | 1, 0x11, WireUint, WireSubMsg, 0x03, // SchemaMeta Field #3 (WireMap), len=8, (uint->submsg), count=1
		0x13,                                          // child key = 9
		0x07,                                          // child submsg len = 3
		(((1 << 4) | WireString) << 1) | 1, 0x15, 'A', // child type_name claims len 10 (0x15), only 1 byte follows!
	}

	// 18. 40-Level Deeply Nested WireSubMsg Bomb (exceeds MaxNestingDepth = 32)
	var deepBomb []byte // innermost empty sub-message (0 bytes)
	for range 40 {
		var outer []byte
		outer = appendTag(outer, 4, WireSubMsg) // Field #4 (Primary in TreeNode)
		outer = AppendVarint(outer, uint64(len(deepBomb)))
		outer = append(outer, deepBomb...)
		deepBomb = outer
	}

	// 19. Tag with field number 536870912 (exceeds max Protobuf 29-bit field number 536870911)
	var fieldNumExceeds29Bit []byte
	fieldNumExceeds29Bit = AppendVarint(fieldNumExceeds29Bit, (uint64(536870912)<<4)|uint64(WireUint))
	fieldNumExceeds29Bit = AppendVarint(fieldNumExceeds29Bit, 1)

	return []InvalidWireCase{
		{
			Name:        "malformed_truncated_1b_of_2b_tag",
			Category:    "TruncatedTag",
			Description: "1-byte slice containing the first byte of a 2-byte Prefix-Varint tag (TZCNT=1)",
			WireHex:     "02",
		},
		{
			Name:        "malformed_truncated_2b_of_4b_tag",
			Category:    "TruncatedTag",
			Description: "2-byte slice containing only 2 bytes of a 4-byte Prefix-Varint tag (TZCNT=2)",
			WireHex:     "0400",
		},
		{
			Name:        "malformed_truncated_2b_varint_payload",
			Category:    "TruncatedVarint",
			Description: "Field #1 WireUint tag followed by 1 byte of a 2-byte Prefix-Varint (TZCNT=1)",
			WireHex:     "2102",
		},
		{
			Name:        "malformed_truncated_4b_varint_payload",
			Category:    "TruncatedVarint",
			Description: "Field #1 WireUint tag followed by 2 bytes of a 4-byte Prefix-Varint (TZCNT=2)",
			WireHex:     "210400",
		},
		{
			Name:        "malformed_truncated_9b_varint_payload",
			Category:    "TruncatedVarint",
			Description: "Field #1 WireUint tag followed by 0x00 and only 3 bytes of an 8-byte uint64",
			WireHex:     "2100112233",
		},
		{
			Name:        "malformed_string_length_exceeds_packet",
			Category:    "LengthOutOfBounds",
			Description: "Field #2 WireString claims length 100 in a 3-byte packet",
			WireHex:     "47c961",
		},
		{
			Name:        "malformed_bytes_uint64_max_length_overflow",
			Category:    "LengthOutOfBounds",
			Description: "Field #7 WireBytes with 9-byte MaxUint64 length (tests integer overflow guard)",
			WireHex:     "e900ffffffffffffffff",
		},
		{
			Name:        "malicious_uint_arr_inner_varint_size_mismatch",
			Category:    "SizeMismatch",
			Description: "WireArray(WireUint) outer byteLen=4 cuts off in the middle of a 2-byte element varint",
			WireHex:     hex.EncodeToString(uintArrSizeMismatch),
		},
		{
			Name:        "malicious_string_arr_inner_len_exceeds_outer",
			Category:    "SizeMismatch",
			Description: "WireArray(WireString) outer byteLen=4 contains an element claiming 10 bytes",
			WireHex:     hex.EncodeToString(strArrInnerExceedsOuter),
		},
		{
			Name:        "malicious_submsg_outer_len_exceeds_packet",
			Category:    "SizeMismatch",
			Description: "WireSubMsg outer length claims 50 bytes when only 2 bytes follow",
			WireHex:     hex.EncodeToString(subMsgOuterExceedsPkt),
		},
		{
			Name:        "malicious_submsg_inner_truncated_field",
			Category:    "CorruptSubMsg",
			Description: "WireSubMsg outer length is 2 bytes, cutting off an inner 2-byte Prefix-Varint value",
			WireHex:     hex.EncodeToString(subMsgInnerTruncated),
		},
		{
			Name:        "malicious_submsg_arr_elem_len_exceeds_array",
			Category:    "CorruptSubMsgArr",
			Description: "WireArray(WireSubMsg) element length claims 20 bytes inside a 5-byte array container",
			WireHex:     hex.EncodeToString(subMsgArrElemExceeds),
		},
		{
			Name:        "malicious_submsg_arr_truncated_elem_len",
			Category:    "CorruptSubMsgArr",
			Description: "WireArray(WireSubMsg) body ends in the middle of an element's 2-byte length prefix",
			WireHex:     hex.EncodeToString(subMsgArrTruncatedElemLen),
		},
		{
			Name:        "malicious_submsg_arr_corrupt_inner_element",
			Category:    "CorruptSubMsgArr",
			Description: "WireArray(WireSubMsg) element contains a truncated inner varint",
			WireHex:     hex.EncodeToString(subMsgArrCorruptElem),
		},
		{
			Name:        "malformed_truncated_fixed32",
			Category:    "TruncatedFixed",
			Description: "Field #5 WireFixed32 with only 2 payload bytes instead of 4",
			WireHex:     "b51122",
		},
		{
			Name:        "malformed_truncated_fixed64",
			Category:    "TruncatedFixed",
			Description: "Field #6 WireFixed64 with only 5 payload bytes instead of 8",
			WireHex:     "d71122334455",
		},
		{
			Name:        "malformed_fixed32_arr_unaligned_byte_len",
			Category:    "TruncatedFixed",
			Description: "Field #1 WireArray(WireFixed32) with remaining bytes=3 (not divisible by 4)",
			WireHex:     hex.EncodeToString(fixed32ArrUnaligned),
		},
		{
			Name:        "malformed_fixed64_arr_unaligned_byte_len",
			Category:    "TruncatedFixed",
			Description: "Field #1 WireArray(WireFixed64) with remaining bytes=5 (not divisible by 8)",
			WireHex:     hex.EncodeToString(fixed64ArrUnaligned),
		},
		{
			Name:        "malformed_wire_extended_empty_body",
			Category:    "CorruptWireExtended",
			Description: "Field #1 WireExtended (15) with byteLen=0 (missing required 1B ExtType header)",
			WireHex:     hex.EncodeToString(extendedEmpty),
		},
		{
			Name:        "malformed_wire_map_count_exceeds_body",
			Category:    "CorruptWireMap",
			Description: "Field #12 WireMap claiming 10,000 entries inside a 2-byte map body",
			WireHex:     hex.EncodeToString(mapOOMBomb),
		},
		{
			Name:        "malicious_wire_map_trailing_bytes",
			Category:    "CorruptWireMap",
			Description: "Field #12 WireMap where 2 extra unparsed bytes remain after `count` entries",
			WireHex:     hex.EncodeToString(mapTrailingBytes),
		},
		{
			Name:        "malformed_field0_wrong_wire_type",
			Category:    "CorruptField0",
			Description: "Field #0 tag at byte 0 has WireUint instead of WireSubMsg (0x0B)",
			WireHex:     "0105",
		},
		{
			Name:        "malicious_field0_corrupt_fields_map",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta fields map has invalid MapType 0x00 instead of 0x03 (uint32 -> string)",
			WireHex:     hex.EncodeToString(field0CorruptFieldsMap),
		},
		{
			Name:        "malicious_field0_corrupt_children_map",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta children map contains a child SchemaMeta with truncated type_name",
			WireHex:     hex.EncodeToString(field0CorruptChildrenMap),
		},
		{
			Name:        "malicious_nested_submsg_depth_40_bomb",
			Category:    "MaliciousDepthBomb",
			Description: "40-level nested WireSubMsg chain exceeding MaxNestingDepth (32)",
			WireHex:     hex.EncodeToString(deepBomb),
		},
		{
			Name:        "malformed_field_number_exceeds_max_protobuf_29bit",
			Category:    "InvalidTag",
			Description: "Field tag with field number 536870912 (exceeding maximum 29-bit Protobuf field number 536870911)",
			WireHex:     hex.EncodeToString(fieldNumExceeds29Bit),
		},
	}
}

func buildEdgeCaseVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector
	out = append(out, verifyAllTypesAcrossEngines(t,
		"edge_utf8_codepoint_boundaries", "M_EdgeCases",
		"Strings at every UTF-8 encoding-width boundary (U+0000, U+007F, U+0080, U+07FF, U+0800, U+FFFF, U+10000, U+10FFFF) plus ZWJ emoji sequences in singular, array, map-key, nested and overflow string fields",
		&TestAllTypes{
			F6String:       "\x00\x7f\u0080\u07ff\u0800\uffff\U00010000\U0010ffff",
			F8SubMsg:       &AllTypesSubMsg{Label: "👩‍👩‍👧‍👦"},
			F9StringArr:    []string{"", "\x00", "\U0010ffff", "é"},
			F11SubMsgArr:   []AllTypesSubMsg{{Label: "\u07ff"}, {Label: ""}},
			F12MapStrUint:  map[string]uint64{"": 0, "\x00": 1, "\U0010ffff": 2, "🚀": 3},
			F20OverflowStr: "\ufffd",
		}))
	out = append(out, verifyAllTypesAcrossEngines(t,
		"edge_integer_extremes", "M_EdgeCases",
		"Minimum and maximum values for every integer field, including 9-byte varints and ZigZag extremes",
		&TestAllTypes{
			F1Uint32: math.MaxUint32, F2Uint64: math.MaxUint64,
			F3Sint32: math.MinInt32, F4Sint64: math.MinInt64,
			F10Uint32Arr:  []uint32{0, 127, 128, 16383, 16384, 1<<29 - 1, 1 << 29, math.MaxUint32},
			F12MapStrUint: map[string]uint64{"max": math.MaxUint64, "b9": 1 << 29, "b4": 1<<29 - 1},
			F15Fixed32:    math.MaxUint32, F16Fixed64: math.MaxUint64,
		}))
	out = append(out, verifyAllTypesAcrossEngines(t,
		"edge_integer_positive_extremes", "M_EdgeCases",
		"Maximum positive ZigZag values and varint width boundaries",
		&TestAllTypes{F1Uint32: 1 << 29, F2Uint64: 1<<29 - 1, F3Sint32: math.MaxInt32, F4Sint64: math.MaxInt64}))
	out = append(out, verifyAllTypesAcrossEngines(t,
		"edge_empty_collections_and_empty_submsg", "M_EdgeCases",
		"Present-but-empty sub-message, arrays (string, uint, submsg) and map; each container keeps its type header",
		&TestAllTypes{F8SubMsg: &AllTypesSubMsg{}, F9StringArr: []string{}, F10Uint32Arr: []uint32{},
			F11SubMsgArr: []AllTypesSubMsg{}, F12MapStrUint: map[string]uint64{}}))

	// Overlong (non-minimal) varints in tag, value, length, count positions are valid.
	ov9 := func(v uint64) []byte {
		b := []byte{0}
		for i := 0; i < 8; i++ {
			b = append(b, byte(v>>(8*i)))
		}
		return b
	}
	var ov []byte
	ov = append(ov, 0x42, 0x00) // overlong 2-byte tag: (field 1 << 4 | WireUint) << 2 | 2
	ov = append(ov, ov9(42)...)
	ov = appendTag(ov, 6, WireString)
	ov = append(ov, ov9(3)...)
	ov = append(ov, "abc"...)
	ov = appendTag(ov, 10, WireArray)
	ov = append(ov, ov9(1+9+1)...)
	ov = append(ov, WireUint)
	ov = append(ov, ov9(1)...)
	ov = append(ov, 0x0F)
	var got TestAllTypes
	if err := Unmarshal(ov, &got); err != nil || got.F1Uint32 != 42 || got.F6String != "abc" || len(got.F10Uint32Arr) != 1 || got.F10Uint32Arr[0] != 7 {
		t.Fatalf("overlong varint vector: %+v, %v", got, err)
	}
	blindOv, err := DecodeBlind(ov)
	if err != nil {
		t.Fatalf("DecodeBlind(overlong): %v", err)
	}
	out = append(out, ConformanceVector{
		Name:          "edge_overlong_varints_every_position",
		Category:      "M_EdgeCases",
		Description:   "Non-minimal 2-byte tag and 9-byte value, string length, array length and array count varints are valid and decode to the minimal-encoding values",
		Schema:        "TestAllTypes",
		WireHex:       hex.EncodeToString(ov),
		WireByteLen:   len(ov),
		PresentFields: inspectPresentFields(ov),
		ExpectedBlind: blindOv,
	})
	return out
}

// buildEdgeInvalidWireCases lists malformed packets added by the edge-case
// audit. Every one of them MUST be rejected by a full validating (blind) decoder.
func buildEdgeInvalidWireCases() []InvalidWireCase {
	var out []InvalidWireCase
	add := func(name, category, desc string, raw []byte) {
		out = append(out, InvalidWireCase{Name: name, Category: category, Description: desc, WireHex: hex.EncodeToString(raw)})
	}
	addBlindOnly := func(name, category, desc string, raw []byte) {
		out = append(out, InvalidWireCase{Name: name, Category: category, Description: desc, BlindOnly: true, WireHex: hex.EncodeToString(raw)})
	}
	rv := func(rb byte) []byte { return []byte{rb, 0, 0, 0, 0, 0, 0, 0, 0} }
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// Reserved Prefix-Varint first bytes (low three bits zero, not 0x00).
	for _, rb := range []byte{0x08, 0x10, 0x80, 0xF8} {
		add(fmt.Sprintf("reserved_varint_0x%02x_in_tag", rb), "ReservedVarint",
			fmt.Sprintf("Field tag begins with reserved Prefix-Varint first byte 0x%02x", rb), rv(rb))
		add(fmt.Sprintf("reserved_varint_0x%02x_in_uint_value", rb), "ReservedVarint",
			fmt.Sprintf("Field #1 WireUint value begins with reserved first byte 0x%02x", rb), cat(appendTag(nil, 1, WireUint), rv(rb)))
	}
	add("reserved_varint_in_string_length", "ReservedVarint", "Field #6 WireString length uses reserved first byte 0x18",
		cat(appendTag(nil, 6, WireString), rv(0x18), []byte("abcdefgh")))
	add("reserved_varint_in_array_count", "ReservedVarint", "Field #10 WireArray count uses reserved first byte 0x20",
		cat(appendTag(nil, 10, WireArray), AppendVarint(nil, 10), []byte{WireUint}, rv(0x20)))
	add("reserved_varint_in_map_count", "ReservedVarint", "Field #12 WireMap count uses reserved first byte 0x28",
		cat(appendTag(nil, 12, WireMap), AppendVarint(nil, 11), []byte{WireString, WireUint}, rv(0x28)))
	add("reserved_varint_in_unknown_field_value", "ReservedVarint", "Unknown field #99 WireUint value uses reserved first byte 0x30 (skipping must still reject)",
		cat(appendTag(nil, 99, WireUint), rv(0x30), AppendVarint(appendTag(nil, 1, WireUint), 1)))
	add("reserved_varint_in_nested_submsg", "ReservedVarint", "WireSubMsg body contains a WireUint whose value uses reserved first byte 0x40",
		cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 10), appendTag(nil, 1, WireUint), rv(0x40)))

	// Invalid UTF-8 in WireString payloads.
	str := func(f uint16, s string) []byte {
		return cat(appendTag(nil, f, WireString), AppendVarint(nil, uint64(len(s))), []byte(s))
	}
	add("invalid_utf8_lone_ff", "InvalidUTF8", "Field #6 WireString containing byte 0xFF", str(6, "\xff"))
	add("invalid_utf8_overlong_nul", "InvalidUTF8", "Field #6 WireString containing overlong NUL C0 80", str(6, "\xc0\x80"))
	add("invalid_utf8_surrogate", "InvalidUTF8", "Field #6 WireString containing UTF-16 surrogate ED A0 80", str(6, "\xed\xa0\x80"))
	add("invalid_utf8_above_max_codepoint", "InvalidUTF8", "Field #6 WireString containing F4 90 80 80 (> U+10FFFF)", str(6, "\xf4\x90\x80\x80"))
	add("invalid_utf8_truncated_sequence", "InvalidUTF8", "Field #20 WireString ending in a truncated 3-byte sequence", str(20, "ok\xe2\x82"))
	add("invalid_utf8_in_string_array", "InvalidUTF8", "Field #9 WireArray(WireString) element containing 0xFF",
		cat(appendTag(nil, 9, WireArray), AppendVarint(nil, 4), []byte{WireString, 0x03, 0x03, 0xff}))
	add("invalid_utf8_in_map_key", "InvalidUTF8", "Field #12 WireMap(WireString, WireUint) key containing 0xFF",
		cat(appendTag(nil, 12, WireMap), AppendVarint(nil, 6), []byte{WireString, WireUint, 0x03, 0x03, 0xff, 0x03}))
	addBlindOnly("invalid_utf8_in_map_value", "InvalidUTF8", "WireMap(WireUint, WireString) value containing 0xFF",
		cat(appendTag(nil, 13, WireMap), AppendVarint(nil, 6), []byte{WireUint, WireString, 0x03, 0x03, 0x03, 0xff}))
	add("invalid_utf8_in_nested_submsg", "InvalidUTF8", "WireSubMsg Field #8 whose Field #2 string contains 0xFF",
		cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 3), str(2, "\xff")))
	add("invalid_utf8_in_field0_type_name", "InvalidUTF8", "Field #0 SchemaMeta type_name containing 0xFF",
		(&SchemaMeta{TypeName: "\xff"}).AppendField0(nil, true))
	add("invalid_utf8_in_field0_field_name", "InvalidUTF8", "Field #0 SchemaMeta fields-map name containing 0xFF",
		(&SchemaMeta{Fields: map[uint32]string{1: "\xff"}}).AppendField0(nil, true))

	// Inconsistent wire shapes for one field number within one message.
	addBlindOnly("shape_change_uint_then_string", "ShapeMismatch", "Field #1 appears as WireUint then as WireString in the same message",
		cat(AppendVarint(appendTag(nil, 1, WireUint), 1), str(1, "x")))
	addBlindOnly("shape_change_submsg_then_uint", "ShapeMismatch", "Field #3 appears as WireSubMsg then as WireUint",
		cat(appendTag(nil, 3, WireSubMsg), AppendVarint(nil, 0), AppendVarint(appendTag(nil, 3, WireUint), 1)))
	addBlindOnly("shape_change_array_element_type", "ShapeMismatch", "Field #10 appears as WireArray(WireUint) then WireArray(WireFixed64)",
		cat(appendTag(nil, 10, WireArray), AppendVarint(nil, 3), []byte{WireUint, 0x03, 0x03},
			appendTag(nil, 10, WireArray), AppendVarint(nil, 10), []byte{WireFixed64, 0x03, 1, 0, 0, 0, 0, 0, 0, 0}))
	addBlindOnly("shape_change_map_value_type", "ShapeMismatch", "Field #12 appears as WireMap(String,Uint) then WireMap(String,String)",
		cat(appendTag(nil, 12, WireMap), AppendVarint(nil, 6), []byte{WireString, WireUint, 0x03, 0x03, 'a', 0x03},
			appendTag(nil, 12, WireMap), AppendVarint(nil, 7), []byte{WireString, WireString, 0x03, 0x03, 'a', 0x03, 'b'}))
	addBlindOnly("field0_name_collision", "CorruptField0", "Field #0 names both field #1 and field #2 \"dup\" while both are present",
		cat((&SchemaMeta{Fields: map[uint32]string{1: "dup", 2: "dup"}}).AppendField0(nil, true),
			AppendVarint(appendTag(nil, 1, WireUint), 1), AppendVarint(appendTag(nil, 2, WireUint), 2)))

	// Invalid element / key / value type codes and payloads.
	arr := func(f uint16, body ...byte) []byte {
		return cat(appendTag(nil, f, WireArray), AppendVarint(nil, uint64(len(body))), body)
	}
	mp := func(f uint16, body ...byte) []byte {
		return cat(appendTag(nil, f, WireMap), AppendVarint(nil, uint64(len(body))), body)
	}
	add("array_element_type_bool_true", "CorruptWireArray", "WireArray element type 3 (WireBoolTrue is a tag literal, not a value type)", arr(10, WireBoolTrue, 0x01))
	add("array_element_type_16", "CorruptWireArray", "WireArray element type 16 (out of 4-bit range)", arr(10, 16, 0x01))
	add("array_bool_byte_2", "CorruptWireArray", "WireArray(WireBoolFalse) containing boolean byte 0x02", arr(10, WireBoolFalse, 0x03, 0x02))
	add("array_bool_byte_ff", "CorruptWireArray", "WireArray(WireBoolFalse) containing boolean byte 0xFF", arr(10, WireBoolFalse, 0x03, 0xFF))
	add("array_trailing_bytes_after_count", "CorruptWireArray", "WireArray(WireUint) with count=1 followed by an extra element byte", arr(10, WireUint, 0x03, 0x03, 0x05))
	add("array_count_exceeds_body", "CorruptWireArray", "WireArray(WireString) claiming 3 elements with 1 byte of body", arr(9, WireString, 0x07, 0x01))
	add("array_empty_body", "CorruptWireArray", "WireArray with byteLen 0 (missing ElementType and Count)", arr(10))
	for _, k := range []byte{WireBoolTrue, WireFloat32, WireFloat64, WireBytes, WireSubMsg, WireArray, WireMap, WireExtended, 16} {
		add(fmt.Sprintf("map_key_type_%d", k), "CorruptWireMap", fmt.Sprintf("WireMap with invalid KeyType %d", k), mp(12, k, WireUint, 0x01))
	}
	add("map_value_type_bool_true", "CorruptWireMap", "WireMap with ValueType 3 (WireBoolTrue)", mp(12, WireString, WireBoolTrue, 0x01))
	add("map_bool_key_byte_2", "CorruptWireMap", "WireMap(WireBoolFalse, WireUint) with key byte 0x02", mp(13, WireBoolFalse, WireUint, 0x03, 0x02, 0x03))
	add("map_empty_body", "CorruptWireMap", "WireMap with byteLen 0 (missing KeyType, ValueType, Count)", mp(12))
	add("map_header_only_two_bytes", "CorruptWireMap", "WireMap body with KeyType and ValueType but no Count", mp(12, WireString, WireUint))

	// Malformed unknown containers and fixed-width array count/size mismatches.
	add("unknown_wire_array_short_body", "CorruptWireArray", "Unknown field #999 WireArray with 1-byte body (missing Count)", arr(999, WireUint))
	add("unknown_wire_map_short_body", "CorruptWireMap", "Unknown field #999 WireMap with 2-byte body (missing Count)", mp(999, WireString, WireUint))
	add("unknown_wire_extended_empty_body", "CorruptWireExtended", "Unknown field #999 WireExtended with 0-byte body",
		cat(appendTag(nil, 999, WireExtended), AppendVarint(nil, 0)))
	add("fixed32_array_size_mismatch_short", "CorruptWireArray", "WireArray(WireFixed32) declaring count=2 with only 6 payload bytes",
		arr(99, WireFixed32, 0x05, 1, 2, 3, 4, 5, 6))
	add("fixed32_array_size_mismatch_trailing", "CorruptWireArray", "WireArray(WireFixed32) declaring count=1 with 8 payload bytes",
		arr(99, WireFixed32, 0x03, 1, 2, 3, 4, 5, 6, 7, 8))
	add("fixed64_array_size_mismatch_short", "CorruptWireArray", "WireArray(WireFixed64) declaring count=1 with only 4 payload bytes",
		arr(99, WireFixed64, 0x03, 1, 2, 3, 4))

	// Field #0 misuse anywhere in the packet.
	add("field0_wrong_wire_type_mid_packet", "CorruptField0", "Field #0 with WireUint appearing after a valid field",
		cat(AppendVarint(appendTag(nil, 1, WireUint), 1), []byte{0x01, 0x03}))
	add("field0_corrupt_after_valid_field0", "CorruptField0", "A valid Field #0 followed later by a Field #0 whose SchemaMeta is truncated",
		cat((&SchemaMeta{TypeName: "T"}).AppendField0(nil, true), AppendVarint(appendTag(nil, 1, WireUint), 1),
			[]byte{0x19, 0x07, (((1 << 4) | WireString) << 1) | 1, 0x15, 'A'}))
	add("field0_corrupt_inside_submsg", "CorruptField0", "Nested WireSubMsg containing a Field #0 with a wrong-type SchemaMeta fields map",
		cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 7), []byte{0x19, 0x0B, (((2 << 4) | WireMap) << 1) | 1, 0x07, WireUint, WireUint, 0x01}))

	// Nesting: arrays and maps count toward the 32-level limit.
	nested := []byte{WireUint, 0x01} // innermost empty WireArray(WireUint) body
	for i := 0; i < 33; i++ {
		body := cat([]byte{WireArray, 0x03}, AppendVarint(nil, uint64(len(nested))), nested)
		nested = body
	}
	add("nested_array_depth_34_bomb", "MaliciousDepthBomb", "WireArray of WireArray nested 34 levels deep (arrays count toward MaxNestingDepth = 32)",
		cat(appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(nested))), nested))
	return out
}

func exerciseAllReadersNoPanic(raw []byte) {
	// 1. Table-driven Unmarshal into TestAllTypes, TreeNode, and pb.PeerUpdate
	var allTypes TestAllTypes
	_ = Unmarshal(raw, &allTypes)
	var allTypesZC TestAllTypes
	_ = UnmarshalZeroCopy(raw, &allTypesZC)

	var tree TreeNode
	_ = Unmarshal(raw, &tree)

	var peer pb.PeerUpdate
	_ = Unmarshal(raw, &peer)

	// 2. Plugin-generated UnmarshalOmniBuf (both copy and zeroCopy)
	var peerPlugin pb.PeerUpdate
	_ = peerPlugin.UnmarshalOmniBuf(raw, false)
	var peerPluginZC pb.PeerUpdate
	_ = peerPluginZC.UnmarshalOmniBuf(raw, true)

	// 3. Plugin-generated pb.OpaquePeerUpdate lazy getters
	var pbOp pb.OpaquePeerUpdate
	if err := pbOp.Unmarshal(raw); err == nil {
		_ = pbOp.GetAsn()
		_ = pbOp.GetRouterId()
		_ = pbOp.GetActive()
		_ = pbOp.GetUptimeSec()
		_ = pbOp.GetRssiDbm()
		_ = pbOp.GetCpuLoad()
		_ = pbOp.TagsLen()
		_ = pbOp.AppendTagsInto(nil)
		_ = pbOp.PrefixesLen()
		_ = pbOp.AppendPrefixesInto(nil)
		loc := pbOp.GetLocation()
		_ = loc.GetRegion()
		_ = loc.GetDatacenter()
		_ = loc.GetCity()
		_ = loc.GetRack()
		_ = loc.GetLatitude()
		_ = loc.GetLongitude()
		nLen := pbOp.NeighborsLen()
		for i := 0; i < nLen && i < 4; i++ {
			nb := pbOp.GetNeighbors(i)
			_ = nb.GetPeerAsn()
			_ = nb.GetRouter()
			_ = nb.GetLatencyUs()
			_ = nb.GetEstablished()
		}
		_ = pbOp.GetSequence()
		pbOp.SetAsn(1)
		pbOp.SetRouterId("r")
		_ = pbOp.MarshalAppend(nil)
	}

	// 4. Header-Hop readers across 1-byte tags (1), container fields (12), and 2-byte overflow tags (16)
	for _, f := range []uint16{1, 12, 16} {
		_, _, _ = LocateField(raw, f)
		_, _ = ReadUint(raw, f)
		_, _ = ReadInt(raw, f)
		_, _ = ReadBool(raw, f)
		_, _ = ReadFloat32(raw, f)
		_, _ = ReadFloat64(raw, f)
		_, _ = ReadString(raw, f)
		_, _ = ReadStringZeroCopy(raw, f)
		_, _ = ReadBytes(raw, f)
		_, _ = ReadStringArr(raw, f)
		_, _ = ReadUint32Arr(raw, f)
		_, _ = ReadSintArr(raw, f)
		_, _ = ReadFloat32Arr(raw, f)
		_, _ = ReadFloat64Arr(raw, f)
		_, _ = ReadSubMsg(raw, f)
		_, _ = ReadSubMsgArrElem(raw, f, 0)
		_, _ = ReadNestedStringZeroCopy(raw, f, 3)
		_, _ = ReadArrNestedStringZeroCopy(raw, f, 0, 2)
		_, _ = LookupMapStringUint(raw, f, "k")
	}
}

func buildReviewLearningVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector

	// N1: Embedded submessage > 16 KiB triggering 2B -> 4B Prefix-Varint length shift
	{
		peerShift := SamplePeerUpdate()
		peerShift.Location.Datacenter = strings.Repeat("d", 20480)
		wireShift := EncodePeerOmniBufDirect(nil, &peerShift)
		wireTable, err := Marshal(&peerShift)
		if err != nil {
			t.Fatalf("Marshal(peerShift) failed: %v", err)
		}
		wirePlugin := SamplePBPeerUpdate(&peerShift).MarshalOmniBufAppend(nil)
		if !bytes.Equal(wireShift, wireTable) {
			t.Fatalf("embedded_submsg_over_16kib_shift direct vs table mismatch")
		}
		if len(wirePlugin) != len(wireShift)-1 {
			t.Fatalf("embedded_submsg_over_16kib_shift plugin len = %d, want %d", len(wirePlugin), len(wireShift)-1)
		}
		var shiftOut PeerUpdate
		if err := DecodePeerOmniBufInto(wirePlugin, &shiftOut, false); err != nil || !reflect.DeepEqual(shiftOut, peerShift) {
			t.Fatalf("embedded_submsg_over_16kib_shift plugin round-trip mismatch: err=%v", err)
		}
		blindShift, err := DecodeBlind(wireShift)
		if err != nil {
			t.Fatalf("DecodeBlind(wireShift) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "embedded_submsg_over_16kib_shift",
			Category:      "N_ReviewLearnings",
			Description:   "PeerUpdate with 20 KiB Location.Datacenter forcing 2B to 4B submessage length expansion before trailing Neighbors and Sequence",
			Schema:        "PeerUpdate",
			WireHex:       hex.EncodeToString(wireShift),
			WireByteLen:   len(wireShift),
			PresentFields: inspectPresentFields(wireShift),
			ExpectedBlind: blindShift,
		})
	}

	// N2: Cascading nested submessage > 16 KiB forcing 6 enclosing container shifts
	{
		clusterShift := &NestedCluster{
			ClusterName: "eu-fra-cascade-shift",
			Racks: []NestedRack{
				{
					RackID: 1,
					Zone:   "az-1",
					Servers: []NestedServer{
						{
							ServerID: 10,
							Hostname: "srv-10.az1",
							NICs: []NestedNIC{
								{IfIndex: 1, MAC: strings.Repeat("m", 18432), IPs: []uint32{0x0A000001, 0x0A000002}},
								{IfIndex: 2, MAC: "00:aa:bb:cc:dd:ee", IPs: []uint32{0x0A000101}},
							},
						},
						{
							ServerID: 11,
							Hostname: "srv-11.az1",
							NICs: []NestedNIC{
								{IfIndex: 1, MAC: "00:11:22:33:44:55", IPs: []uint32{0x0A000201}},
							},
						},
					},
				},
				{
					RackID: 2,
					Zone:   "az-2",
					Servers: []NestedServer{
						{
							ServerID: 20,
							Hostname: "srv-20.az2",
							NICs: []NestedNIC{
								{IfIndex: 1, MAC: "00:66:77:88:99:aa", IPs: []uint32{0x0A010001}},
							},
						},
					},
				},
			},
			Epoch: 1700000099,
		}
		wireCascade, err := MarshalDeterministic(clusterShift)
		if err != nil {
			t.Fatalf("MarshalDeterministic(clusterShift) failed: %v", err)
		}
		var gotCascade NestedCluster
		if err := Unmarshal(wireCascade, &gotCascade); err != nil || !reflect.DeepEqual(&gotCascade, clusterShift) {
			t.Fatalf("Unmarshal(clusterShift) mismatch: %v", err)
		}
		blindCascade, err := DecodeBlind(wireCascade)
		if err != nil {
			t.Fatalf("DecodeBlind(wireCascade) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "cascading_nested_submsg_over_16kib_shift",
			Category:      "N_ReviewLearnings",
			Description:   "NestedCluster with an 18 KiB inner NestedNIC.MAC forcing 6 cascading 2B to 4B container length shifts across sibling servers and racks",
			Schema:        "NestedCluster",
			WireHex:       hex.EncodeToString(wireCascade),
			WireByteLen:   len(wireCascade),
			PresentFields: inspectPresentFields(wireCascade),
			ExpectedBlind: blindCascade,
		})
	}

	// N3: Repeated submessage array with 150 elements (> 127 element count varint)
	{
		items := make([]AllTypesSubMsg, 150)
		for i := range items {
			items[i] = AllTypesSubMsg{
				ID:    uint32(i + 1),
				Label: fmt.Sprintf("item-%03d", i),
				Flag:  i%2 == 0,
				Score: int64(-10 * i),
			}
		}
		out = append(out, verifyAllTypesAcrossEngines(t,
			"repeated_submsg_over_127_elements", "N_ReviewLearnings",
			"TestAllTypes with 150 AllTypesSubMsg elements exercising 2-byte Prefix-Varint element counts above 127",
			&TestAllTypes{F1Uint32: 150, F11SubMsgArr: items}))
	}

	// N4: IEEE-754 negative zero (-0.0) inside nested submessage and root float64
	{
		peerNegZero := SamplePeerUpdate()
		peerNegZero.CPULoad = math.Float64frombits(0x8000000000000000)
		peerNegZero.Location.Latitude = math.Float32frombits(0x80000000)
		peerNegZero.Location.Longitude = math.Float32frombits(0x80000000)
		wireNZ := EncodePeerOmniBufDirect(nil, &peerNegZero)
		wireNZTable, err := Marshal(&peerNegZero)
		if err != nil {
			t.Fatalf("Marshal(peerNegZero) failed: %v", err)
		}
		wireNZPlugin := SamplePBPeerUpdate(&peerNegZero).MarshalOmniBufAppend(nil)
		if !bytes.Equal(wireNZ, wireNZTable) {
			t.Fatalf("float_neg_zero_in_submsg_and_repeated_submsg direct vs table mismatch")
		}
		if len(wireNZPlugin) != len(wireNZ)-1 {
			t.Fatalf("float_neg_zero_in_submsg_and_repeated_submsg plugin len = %d, want %d", len(wireNZPlugin), len(wireNZ)-1)
		}
		var nzOut PeerUpdate
		if err := DecodePeerOmniBufInto(wireNZPlugin, &nzOut, false); err != nil ||
			math.Float64bits(nzOut.CPULoad) != 0x8000000000000000 ||
			math.Float32bits(nzOut.Location.Latitude) != 0x80000000 ||
			math.Float32bits(nzOut.Location.Longitude) != 0x80000000 {
			t.Fatalf("float_neg_zero_in_submsg_and_repeated_submsg plugin -0.0 preservation failed: err=%v", err)
		}
		blindNZ, err := DecodeBlind(wireNZ)
		if err != nil {
			t.Fatalf("DecodeBlind(wireNZ) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "float_neg_zero_in_submsg_and_repeated_submsg",
			Category:      "N_ReviewLearnings",
			Description:   "PeerUpdate with -0.0 in CPULoad, Location.Latitude, and Location.Longitude verifying IEEE-754 sign-bit preservation in nested submessages",
			Schema:        "PeerUpdate",
			WireHex:       hex.EncodeToString(wireNZ),
			WireByteLen:   len(wireNZ),
			PresentFields: inspectPresentFields(wireNZ),
			ExpectedBlind: blindNZ,
		})
	}

	// N5: Known field with mismatched wire type skipped by schema decoders
	{
		var pktMismatch []byte
		pktMismatch = appendTag(pktMismatch, 1, WireUint)
		pktMismatch = AppendVarint(pktMismatch, 42)
		pktMismatch = appendTag(pktMismatch, 1, WireString)
		pktMismatch = AppendVarint(pktMismatch, uint64(len("ignored")))
		pktMismatch = append(pktMismatch, "ignored"...)
		pktMismatch = appendTag(pktMismatch, 6, WireString)
		pktMismatch = AppendVarint(pktMismatch, uint64(len("kept")))
		pktMismatch = append(pktMismatch, "kept"...)

		var got TestAllTypes
		if err := Unmarshal(pktMismatch, &got); err != nil || got.F1Uint32 != 42 || got.F6String != "kept" {
			t.Fatalf("known_field_mismatched_wire_type_skipped failed: %+v, %v", got, err)
		}
		out = append(out, ConformanceVector{
			Name:          "known_field_mismatched_wire_type_skipped",
			Category:      "N_ReviewLearnings",
			Description:   "TestAllTypes with F1Uint32=42 followed by Field #1 encoded as WireString (\"ignored\") and F6String=\"kept\"; schema decoders skip mismatched wire types",
			Schema:        "TestAllTypes",
			SkipBlind:     true,
			WireHex:       hex.EncodeToString(pktMismatch),
			WireByteLen:   len(pktMismatch),
			PresentFields: inspectPresentFields(pktMismatch),
		})
	}

	// N6: Unknown WireExtended fields with high ExtType codes 0x80 and 0xFF skipped cleanly
	{
		var pktHighExt []byte
		pktHighExt = appendTag(pktHighExt, 1, WireUint)
		pktHighExt = AppendVarint(pktHighExt, 77)
		pktHighExt = appendTag(pktHighExt, 99, WireExtended)
		pktHighExt = AppendVarint(pktHighExt, 5)
		pktHighExt = append(pktHighExt, 0x80, 0xDE, 0xAD, 0xBE, 0xEF)
		pktHighExt = appendTag(pktHighExt, 100, WireExtended)
		pktHighExt = AppendVarint(pktHighExt, 3)
		pktHighExt = append(pktHighExt, 0xFF, 0xCA, 0xFE)
		pktHighExt = appendTag(pktHighExt, 6, WireString)
		pktHighExt = AppendVarint(pktHighExt, uint64(len("after-ext")))
		pktHighExt = append(pktHighExt, "after-ext"...)

		var got TestAllTypes
		if err := Unmarshal(pktHighExt, &got); err != nil || got.F1Uint32 != 77 || got.F6String != "after-ext" {
			t.Fatalf("unknown_wire_extended_high_ext_type_0x80_0xff failed: %+v, %v", got, err)
		}
		out = append(out, ConformanceVector{
			Name:          "unknown_wire_extended_high_ext_type_0x80_0xff",
			Category:      "N_ReviewLearnings",
			Description:   "TestAllTypes containing unknown WireExtended fields with high unsigned ExtType bytes 0x80 and 0xFF skipped by schema decoders",
			Schema:        "TestAllTypes",
			SkipBlind:     true,
			WireHex:       hex.EncodeToString(pktHighExt),
			WireByteLen:   len(pktHighExt),
			PresentFields: inspectPresentFields(pktHighExt),
		})
	}

	// N7: Inner Field #0 empty string clears inherited ancestor field name back to field_<N>
	{
		innerEnc := NewEncoder(64)
		innerEnc.WriteRaw((&SchemaMeta{Fields: map[uint32]string{1: ""}}).AppendField0(nil, true))
		innerEnc.WriteUint(1, 42)
		innerEnc.WriteString(2, "hello")
		innerBytes := append([]byte(nil), innerEnc.Finish()...)

		outerEnc := NewEncoder(128)
		outerEnc.WriteRaw((&SchemaMeta{
			Fields: map[uint32]string{8: "sub"},
			Children: map[uint32]*SchemaMeta{
				8: {Fields: map[uint32]string{1: "inherited_id", 2: "kept_label"}},
			},
		}).AppendField0(nil, true))
		outerEnc.BeginSubMsg(8)
		outerEnc.WriteRaw(innerBytes)
		outerEnc.EndSubMsg()
		pktMask := append([]byte(nil), outerEnc.Finish()...)

		blindMask, err := DecodeBlind(pktMask)
		if err != nil {
			t.Fatalf("DecodeBlind(pktMask) failed: %v", err)
		}
		subMap, _ := blindMask["sub"].(map[string]any)
		if subMap["field_1"] != uint64(42) || subMap["kept_label"] != "hello" {
			t.Fatalf("field0_empty_string_clears_inherited_name mismatch: %+v", blindMask)
		}
		out = append(out, ConformanceVector{
			Name:          "field0_empty_string_clears_inherited_name",
			Category:      "N_ReviewLearnings",
			Description:   "Inner Field #0 setting fields[1]=\"\" clears inherited outer child name back to field_1 while keeping sibling inherited names",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pktMask),
			WireByteLen:   len(pktMask),
			PresentFields: inspectPresentFields(pktMask),
			ExpectedBlind: blindMask,
		})
	}

	// Helper to encode a raw SchemaMeta body (without outer Field #0 tag/len)
	encodeSchemaMetaBody := func(m *SchemaMeta) []byte {
		full := m.AppendField0(nil, true)
		_, tn := DecodeVarint(full)
		_, ln := DecodeVarint(full[tn:])
		return full[tn+ln:]
	}

	// N8: Duplicate child key inside a single SchemaMeta.children WireMap replaces prior entry
	{
		childOld := encodeSchemaMetaBody(&SchemaMeta{Fields: map[uint32]string{1: "old_id", 2: "old_label"}})
		childNew := encodeSchemaMetaBody(&SchemaMeta{Fields: map[uint32]string{1: "new_id"}})

		var f0Body []byte
		f0Body = appendTag(f0Body, 2, WireMap)
		var fieldsMap []byte
		fieldsMap = append(fieldsMap, WireUint, WireString)
		fieldsMap = AppendVarint(fieldsMap, 1)
		fieldsMap = AppendVarint(fieldsMap, 8)
		fieldsMap = AppendVarint(fieldsMap, 3)
		fieldsMap = append(fieldsMap, "sub"...)
		f0Body = AppendVarint(f0Body, uint64(len(fieldsMap)))
		f0Body = append(f0Body, fieldsMap...)

		f0Body = appendTag(f0Body, 3, WireMap)
		var childMap []byte
		childMap = append(childMap, WireUint, WireSubMsg)
		childMap = AppendVarint(childMap, 2)
		childMap = AppendVarint(childMap, 8)
		childMap = AppendVarint(childMap, uint64(len(childOld)))
		childMap = append(childMap, childOld...)
		childMap = AppendVarint(childMap, 8)
		childMap = AppendVarint(childMap, uint64(len(childNew)))
		childMap = append(childMap, childNew...)
		f0Body = AppendVarint(f0Body, uint64(len(childMap)))
		f0Body = append(f0Body, childMap...)

		enc := NewEncoder(128)
		var rawF0 []byte
		rawF0 = appendTag(rawF0, 0, WireSubMsg)
		rawF0 = AppendVarint(rawF0, uint64(len(f0Body)))
		rawF0 = append(rawF0, f0Body...)
		enc.WriteRaw(rawF0)
		enc.BeginSubMsg(8)
		enc.WriteUint(1, 10)
		enc.WriteString(2, "hi")
		enc.EndSubMsg()
		pktDupKey := append([]byte(nil), enc.Finish()...)

		blindDup, err := DecodeBlind(pktDupKey)
		if err != nil {
			t.Fatalf("DecodeBlind(pktDupKey) failed: %v", err)
		}
		subMap, _ := blindDup["sub"].(map[string]any)
		if subMap["new_id"] != uint64(10) || subMap["field_2"] != "hi" {
			t.Fatalf("field0_children_single_map_dup_key_replaces mismatch: %+v", blindDup)
		}
		out = append(out, ConformanceVector{
			Name:          "field0_children_single_map_dup_key_replaces",
			Category:      "N_ReviewLearnings",
			Description:   "Duplicate child key 8 inside a single SchemaMeta.children WireMap replaces the prior child entry rather than merging",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pktDupKey),
			WireByteLen:   len(pktDupKey),
			PresentFields: inspectPresentFields(pktDupKey),
			ExpectedBlind: blindDup,
		})
	}

	// N9: Separate Field #0 blocks merge SchemaMeta.children[k] recursively
	{
		enc := NewEncoder(128)
		enc.WriteRaw((&SchemaMeta{
			Fields: map[uint32]string{8: "sub"},
			Children: map[uint32]*SchemaMeta{
				8: {Fields: map[uint32]string{1: "old_id", 2: "kept_label"}},
			},
		}).AppendField0(nil, true))
		enc.WriteRaw((&SchemaMeta{
			Children: map[uint32]*SchemaMeta{
				8: {Fields: map[uint32]string{1: "new_id"}},
			},
		}).AppendField0(nil, true))
		enc.BeginSubMsg(8)
		enc.WriteUint(1, 10)
		enc.WriteString(2, "hi")
		enc.EndSubMsg()
		pktTwoBlocks := append([]byte(nil), enc.Finish()...)

		blindTwo, err := DecodeBlind(pktTwoBlocks)
		if err != nil {
			t.Fatalf("DecodeBlind(pktTwoBlocks) failed: %v", err)
		}
		subMap, _ := blindTwo["sub"].(map[string]any)
		if subMap["new_id"] != uint64(10) || subMap["kept_label"] != "hi" {
			t.Fatalf("field0_children_two_blocks_merge mismatch: %+v", blindTwo)
		}
		out = append(out, ConformanceVector{
			Name:          "field0_children_two_blocks_merge",
			Category:      "N_ReviewLearnings",
			Description:   "Two separate Field #0 blocks merge SchemaMeta.children[8] recursively, overriding field 1 and preserving field 2",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pktTwoBlocks),
			WireByteLen:   len(pktTwoBlocks),
			PresentFields: inspectPresentFields(pktTwoBlocks),
			ExpectedBlind: blindTwo,
		})
	}

	return out
}

func buildReviewInvalidWireCases() []InvalidWireCase {
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	arr := func(f uint16, body ...byte) []byte {
		return cat(appendTag(nil, f, WireArray), AppendVarint(nil, uint64(len(body))), body)
	}
	mp := func(f uint16, body ...byte) []byte {
		return cat(appendTag(nil, f, WireMap), AppendVarint(nil, uint64(len(body))), body)
	}

	// Build Field #0 with SchemaMeta.children nested 16 levels deep (container depth = 1 + 16*2 = 33 > 32)
	var deepSchemaBody []byte
	for i := 0; i < 16; i++ {
		var mapBody []byte
		mapBody = append(mapBody, WireUint, WireSubMsg)
		mapBody = AppendVarint(mapBody, 1)
		mapBody = AppendVarint(mapBody, 1)
		mapBody = AppendVarint(mapBody, uint64(len(deepSchemaBody)))
		mapBody = append(mapBody, deepSchemaBody...)
		deepSchemaBody = cat(appendTag(nil, 3, WireMap), AppendVarint(nil, uint64(len(mapBody))), mapBody)
	}
	deepField0 := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(deepSchemaBody))), deepSchemaBody)

	// Nested WireArray(WireArray(WireUint)) followed by WireArray(WireArray(WireString)) on Field #99
	innerUintArr := arr(99, WireArray, 0x03, 0x07, WireUint, 0x03, 0x0f)
	innerStrArr := arr(99, WireArray, 0x03, 0x09, WireString, 0x03, 0x03, 'a')

	return []InvalidWireCase{
		{
			Name:        "bool_array_invalid_byte_0x02",
			Category:    "CorruptWireArray",
			Description: "Unknown Field #99 WireArray(WireBoolFalse) containing invalid boolean byte 0x02",
			WireHex:     hex.EncodeToString(arr(99, WireBoolFalse, 0x05, 0x01, 0x02)),
		},
		{
			Name:        "string_array_trailing_bytes",
			Category:    "CorruptWireArray",
			Description: "Known F9StringArr WireArray(WireString) with count=1 followed by trailing unparsed bytes inside ByteLen",
			WireHex:     hex.EncodeToString(arr(9, WireString, 0x03, 0x05, 'o', 'k', 0x03, 'z')),
		},
		{
			Name:        "uint32_array_trailing_bytes",
			Category:    "CorruptWireArray",
			Description: "Known F10Uint32Arr WireArray(WireUint) with count=2 followed by a trailing byte inside ByteLen",
			WireHex:     hex.EncodeToString(arr(10, WireUint, 0x05, 0x03, 0x05, 0x07)),
		},
		{
			Name:        "map_str_uint_trailing_bytes",
			Category:    "CorruptWireMap",
			Description: "Known F12MapStrUint WireMap(WireString, WireUint) with count=1 followed by a trailing byte inside ByteLen",
			WireHex:     hex.EncodeToString(mp(12, WireString, WireUint, 0x03, 0x03, 'k', 0x03, 0x01)),
		},
		{
			Name:        "fixed32_array_trailing_byte",
			Category:    "CorruptWireArray",
			Description: "WireArray(WireFixed32) with count=1 and 5 payload bytes inside ByteLen",
			WireHex:     hex.EncodeToString(arr(99, WireFixed32, 0x03, 1, 2, 3, 4, 5)),
		},
		{
			Name:        "bool_array_trailing_byte",
			Category:    "CorruptWireArray",
			Description: "WireArray(WireBoolFalse) with count=1 and 2 payload bytes inside ByteLen",
			WireHex:     hex.EncodeToString(arr(99, WireBoolFalse, 0x03, 0x01, 0x00)),
		},
		{
			Name:        "concat_split_corrupt_submsg",
			Category:    "CorruptSubMsg",
			Description: "Two F8SubMsg occurrences where occurrence 1 ends mid-varint [0x21, 0x02] and occurrence 2 begins [0x00]",
			WireHex: hex.EncodeToString(cat(
				appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 2), []byte{0x21, 0x02},
				appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 1), []byte{0x00},
			)),
		},
		{
			Name:        "field0_wrong_wire_type_uint",
			Category:    "CorruptField0",
			Description: "Field #0 encoded with WireUint before a valid F1Uint32 field",
			WireHex:     hex.EncodeToString(cat([]byte{0x01, 0x05}, AppendVarint(appendTag(nil, 1, WireUint), 42))),
		},
		{
			Name:        "field0_corrupt_inner_varint",
			Category:    "CorruptField0",
			Description: "Field #0 WireSubMsg containing a truncated inner varint before a valid F1Uint32 field",
			WireHex: hex.EncodeToString(cat(
				appendTag(nil, 0, WireSubMsg), AppendVarint(nil, 2), []byte{0x21, 0x02},
				AppendVarint(appendTag(nil, 1, WireUint), 42),
			)),
		},
		{
			Name:        "field0_children_depth_exceeded",
			Category:    "MaliciousDepthBomb",
			Description: "Field #0 SchemaMeta.children nested 16 levels deep exceeding MaxNestingDepth (1 + 16*2 = 33 > 32)",
			WireHex:     hex.EncodeToString(deepField0),
		},
		{
			Name:        "blind_nested_array_inner_elem_type_conflict",
			Category:    "ShapeMismatch",
			Description: "Field #99 appears as WireArray(WireArray(WireUint)) then WireArray(WireArray(WireString))",
			BlindOnly:   true,
			WireHex:     hex.EncodeToString(cat(innerUintArr, innerStrArr)),
		},
	}
}

func buildAuditHardeningVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector

	// O1: UTF-8 vs UTF-16 surrogate map key sort order
	// Astral codepoints U+10437 and U+1F680 have UTF-8 lead byte 0xF0 (> 0xEE/0xEF),
	// whereas UTF-16 surrogates 0xD801/0xD83D sort below BMP U+E000..U+FFFF.
	out = append(out, verifyAllTypesAcrossEngines(
		t,
		"utf8_vs_utf16_surrogate_map_sort_order",
		"O_AuditHardening",
		"Map with BMP U+E000 / U+FF01 and astral U+10437 / U+1F680 keys enforcing canonical UTF-8 byte sort order",
		&TestAllTypes{
			F1Uint32: 1,
			F12MapStrUint: map[string]uint64{
				"\uE000_pua":       1,
				"！_fullwidth_ff01": 2,
				"𐐷_deseret_10437":  3,
				"🚀_astral_1f680":   4,
			},
		},
	))

	// O2: Exact 64-bit integer precision above 2^53 (catching float64 rounding)
	out = append(out, verifyAllTypesAcrossEngines(
		t,
		"uint64_int64_above_53bit_precision",
		"O_AuditHardening",
		"Exact 2^53+1, -(2^53+1), and MaxUint64-1 values catching IEEE-754 float64 truncation",
		&TestAllTypes{
			F2Uint64:   9007199254740993,
			F4Sint64:   -9007199254740993,
			F16Fixed64: 18446744073709551614,
			F12MapStrUint: map[string]uint64{
				"max_minus_1":      18446744073709551614,
				"two_pow_53_plus1": 9007199254740993,
			},
		},
	))

	// O3: Positive zero reset immediately following negative zero
	{
		msgNeg := &TestAllTypes{
			F13Float32: math.Float32frombits(0x80000000),
			F14Float64: math.Float64frombits(0x8000000000000000),
		}
		out = append(out, verifyAllTypesAcrossEngines(
			t,
			"audit_float_neg_zero_seed",
			"O_AuditHardening",
			"Negative zero (-0.0) seed preceding an omitted-float packet to detect stale -0.0 retention",
			msgNeg,
		))
		out = append(out, verifyAllTypesAcrossEngines(
			t,
			"audit_float_pos_zero_reset_after_neg_zero",
			"O_AuditHardening",
			"Omitted float fields immediately after -0.0 verifying reused dynamic/struct targets reset sign bit to +0.0",
			&TestAllTypes{F1Uint32: 7},
		))
	}

	// O4: Float formatting thresholds inside [1e-6, 1e21)
	out = append(out, verifyAllTypesAcrossEngines(
		t,
		"float_scientific_threshold_values",
		"O_AuditHardening",
		"Floats 0.000125 and 15000000.0 testing fixed-point vs exponent formatting in DecodeBlind JSON",
		&TestAllTypes{
			F13Float32: 0.000125,
			F14Float64: 15000000.0,
		},
	))

	// O5: 4-segment concatenated WireSubMsg, WireArray, and WireMap
	{
		seg1, err := MarshalDeterministic(&TestAllTypes{
			F8SubMsg:      &AllTypesSubMsg{ID: 11},
			F10Uint32Arr:  []uint32{10},
			F12MapStrUint: map[string]uint64{"a": 1},
		})
		if err != nil {
			t.Fatal(err)
		}
		seg2, err := MarshalDeterministic(&TestAllTypes{
			F8SubMsg:      &AllTypesSubMsg{Label: "seg2"},
			F10Uint32Arr:  []uint32{20},
			F12MapStrUint: map[string]uint64{"b": 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		seg3, err := MarshalDeterministic(&TestAllTypes{
			F8SubMsg:      &AllTypesSubMsg{Flag: true},
			F10Uint32Arr:  []uint32{30},
			F12MapStrUint: map[string]uint64{"a": 10},
		})
		if err != nil {
			t.Fatal(err)
		}
		seg4, err := MarshalDeterministic(&TestAllTypes{
			F8SubMsg:      &AllTypesSubMsg{Score: -444},
			F10Uint32Arr:  []uint32{40},
			F12MapStrUint: map[string]uint64{"c": 3},
		})
		if err != nil {
			t.Fatal(err)
		}
		var pkt4 []byte
		pkt4 = append(pkt4, seg1...)
		pkt4 = append(pkt4, seg2...)
		pkt4 = append(pkt4, seg3...)
		pkt4 = append(pkt4, seg4...)

		blind4, err := DecodeBlind(pkt4)
		if err != nil {
			t.Fatalf("DecodeBlind(pkt4) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "concat_4seg_valid_submsg_and_containers",
			Category:      "O_AuditHardening",
			Description:   "Four concatenated TestAllTypes segments merging F8SubMsg, F10Uint32Arr, and F12MapStrUint",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(pkt4),
			WireByteLen:   len(pkt4),
			PresentFields: inspectPresentFields(pkt4),
			ExpectedBlind: blind4,
		})
	}

	// O6: Non-empty WireMap<bool, WireArray> and WireMap<bool, WireMap> in TIER_BLIND
	{
		var pktBoolMap []byte
		// Field #1: map<bool, repeated uint32> {false: [10, 20], true: [30]}
		var arrFalse []byte
		arrFalse = append(arrFalse, WireUint)
		arrFalse = AppendVarint(arrFalse, 2)
		arrFalse = AppendVarint(arrFalse, 10)
		arrFalse = AppendVarint(arrFalse, 20)
		var arrTrue []byte
		arrTrue = append(arrTrue, WireUint)
		arrTrue = AppendVarint(arrTrue, 1)
		arrTrue = AppendVarint(arrTrue, 30)

		var map1Body []byte
		map1Body = append(map1Body, WireBoolFalse, WireArray)
		map1Body = AppendVarint(map1Body, 2)
		map1Body = append(map1Body, 0x00)
		map1Body = AppendVarint(map1Body, uint64(len(arrFalse)))
		map1Body = append(map1Body, arrFalse...)
		map1Body = append(map1Body, 0x01)
		map1Body = AppendVarint(map1Body, uint64(len(arrTrue)))
		map1Body = append(map1Body, arrTrue...)

		pktBoolMap = appendTag(pktBoolMap, 1, WireMap)
		pktBoolMap = AppendVarint(pktBoolMap, uint64(len(map1Body)))
		pktBoolMap = append(pktBoolMap, map1Body...)

		// Field #2: map<bool, map<string, uint64>> {false: {"k0": 100}, true: {"k1": 200}}
		var innerM0 []byte
		innerM0 = append(innerM0, WireString, WireUint)
		innerM0 = AppendVarint(innerM0, 1)
		innerM0 = AppendVarint(innerM0, 2)
		innerM0 = append(innerM0, "k0"...)
		innerM0 = AppendVarint(innerM0, 100)
		var innerM1 []byte
		innerM1 = append(innerM1, WireString, WireUint)
		innerM1 = AppendVarint(innerM1, 1)
		innerM1 = AppendVarint(innerM1, 2)
		innerM1 = append(innerM1, "k1"...)
		innerM1 = AppendVarint(innerM1, 200)

		var map2Body []byte
		map2Body = append(map2Body, WireBoolFalse, WireMap)
		map2Body = AppendVarint(map2Body, 2)
		map2Body = append(map2Body, 0x00)
		map2Body = AppendVarint(map2Body, uint64(len(innerM0)))
		map2Body = append(map2Body, innerM0...)
		map2Body = append(map2Body, 0x01)
		map2Body = AppendVarint(map2Body, uint64(len(innerM1)))
		map2Body = append(map2Body, innerM1...)

		pktBoolMap = appendTag(pktBoolMap, 2, WireMap)
		pktBoolMap = AppendVarint(pktBoolMap, uint64(len(map2Body)))
		pktBoolMap = append(pktBoolMap, map2Body...)

		blindBoolMap, err := DecodeBlind(pktBoolMap)
		if err != nil {
			t.Fatalf("DecodeBlind(pktBoolMap) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "blind_map_bool_key_with_array_and_map_values",
			Category:      "O_AuditHardening",
			Description:   "Non-empty WireMap<bool, WireArray> and WireMap<bool, WireMap> testing 1-byte boolean map key skipping",
			Schema:        "ManualBoolKeyNestedContainers",
			WireHex:       hex.EncodeToString(pktBoolMap),
			WireByteLen:   len(pktBoolMap),
			PresentFields: inspectPresentFields(pktBoolMap),
			ExpectedBlind: sanitizeBlindMapForGoldenJSON(blindBoolMap).(map[string]any),
		})
	}

	// O7: 18-level TreeNode chain (valid <= 32 wire container depth, testing SchemaMeta depth cap on SelfDescribing)
	{
		cur := &TreeNode{ID: 18, Name: "leaf-18", Weight: -18}
		for d := 17; d >= 1; d-- {
			cur = &TreeNode{
				ID:      uint32(d),
				Name:    fmt.Sprintf("node-%d", d),
				Weight:  int64(-d),
				Primary: cur,
			}
		}
		wireTree18, err := MarshalDeterministic(cur)
		if err != nil {
			t.Fatalf("MarshalDeterministic(tree18) failed: %v", err)
		}
		blindTree18, err := DecodeBlind(wireTree18)
		if err != nil {
			t.Fatalf("DecodeBlind(tree18) failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "tree_depth_18_valid_self_describing_cap",
			Category:      "O_AuditHardening",
			Description:   "18-level TreeNode chain within MaxNestingDepth=32 testing SelfDescribing SchemaMeta depth bounding",
			Schema:        "TreeNode",
			WireHex:       hex.EncodeToString(wireTree18),
			WireByteLen:   len(wireTree18),
			PresentFields: inspectPresentFields(wireTree18),
			ExpectedBlind: blindTree18,
		})
	}

	return out
}

func buildAuditInvalidWireCases() []InvalidWireCase {
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// 1. 4-segment concatenated WireSubMsg where segments 1 & 2 are valid and segments 3 & 4 fuse across a truncated varint
	segValidEmpty := cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 0))
	segValidId1 := cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 2), appendTag(nil, 1, WireUint), AppendVarint(nil, 1))
	segTrunc3 := cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 2), []byte{0x21, 0x02})
	segFuse4 := cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 1), []byte{0x01})

	// 7. Unknown WireString field (#99) with invalid UTF-8 [0xFF, 0xFE] left untouched during OpaqueSplice
	badUnknownStrUTF8 := cat(
		appendTag(nil, 1, WireUint), AppendVarint(nil, 42),
		appendTag(nil, 99, WireString), AppendVarint(nil, 2), []byte{0xFF, 0xFE},
	)

	// 2. Field #0 with invalid UTF-8 field name in fields map (key=1, val=[0xC3, 0x28])
	var badF0UTF8Map []byte
	badF0UTF8Map = append(badF0UTF8Map, WireUint, WireString)
	badF0UTF8Map = AppendVarint(badF0UTF8Map, 1)
	badF0UTF8Map = AppendVarint(badF0UTF8Map, 1)
	badF0UTF8Map = AppendVarint(badF0UTF8Map, 2)
	badF0UTF8Map = append(badF0UTF8Map, 0xC3, 0x28)
	badF0UTF8Body := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(badF0UTF8Map))), badF0UTF8Map)
	badF0UTF8 := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(badF0UTF8Body))), badF0UTF8Body, appendTag(nil, 1, WireUint), AppendVarint(nil, 42))

	// 3. Field #0 with illegal key 0 in fields map
	var badF0Key0Map []byte
	badF0Key0Map = append(badF0Key0Map, WireUint, WireString)
	badF0Key0Map = AppendVarint(badF0Key0Map, 1)
	badF0Key0Map = AppendVarint(badF0Key0Map, 0)
	badF0Key0Map = AppendVarint(badF0Key0Map, 3)
	badF0Key0Map = append(badF0Key0Map, 'b', 'a', 'd')
	badF0Key0Body := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(badF0Key0Map))), badF0Key0Map)
	badF0Key0 := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(badF0Key0Body))), badF0Key0Body, appendTag(nil, 1, WireUint), AppendVarint(nil, 42))

	// 4. Field #0 with key > 536870911 (536870912) in fields map
	var badF0KeyMaxMap []byte
	badF0KeyMaxMap = append(badF0KeyMaxMap, WireUint, WireString)
	badF0KeyMaxMap = AppendVarint(badF0KeyMaxMap, 1)
	badF0KeyMaxMap = AppendVarint(badF0KeyMaxMap, 536870912)
	badF0KeyMaxMap = AppendVarint(badF0KeyMaxMap, 3)
	badF0KeyMaxMap = append(badF0KeyMaxMap, 'b', 'a', 'd')
	badF0KeyMaxBody := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(badF0KeyMaxMap))), badF0KeyMaxMap)
	badF0KeyMax := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(badF0KeyMaxBody))), badF0KeyMaxBody, appendTag(nil, 1, WireUint), AppendVarint(nil, 42))

	// 5. Field #0 containing an unknown WireString field (#9) with invalid UTF-8 [0xFF, 0xFE]
	badF0UnknownStrBody := cat(appendTag(nil, 9, WireString), AppendVarint(nil, 2), []byte{0xFF, 0xFE})
	badF0UnknownStr := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(badF0UnknownStrBody))), badF0UnknownStrBody, appendTag(nil, 1, WireUint), AppendVarint(nil, 42))

	// 6. Sub-message nested 33 levels deep (> MaxNestingDepth = 32) on F8SubMsg / unknown submsg
	var deepSub33 []byte
	deepSub33 = cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 9))
	for range 33 {
		deepSub33 = cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(deepSub33))), deepSub33)
	}

	return []InvalidWireCase{
		{
			Name:        "concat_4seg_split_corrupt_submsg",
			Category:    "CorruptSubMsg",
			Description: "Four F8SubMsg occurrences where segments 1 & 2 are valid and segments 3 & 4 fuse across a truncated 2-byte varint",
			WireHex:     hex.EncodeToString(cat(segValidEmpty, segValidId1, segTrunc3, segFuse4)),
		},
		{
			Name:        "field0_invalid_utf8_field_name",
			Category:    "InvalidUTF8",
			Description: "Field #0 SchemaMeta mapping field 1 to invalid UTF-8 bytes [0xC3, 0x28] before a valid F1Uint32",
			WireHex:     hex.EncodeToString(badF0UTF8),
		},
		{
			Name:        "field0_key_zero_invalid",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta fields map containing illegal field number 0",
			WireHex:     hex.EncodeToString(badF0Key0),
		},
		{
			Name:        "field0_key_exceeds_max_field",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta fields map containing field number 536870912 (> 536870911)",
			WireHex:     hex.EncodeToString(badF0KeyMax),
		},
		{
			Name:        "field0_unknown_wire_string_invalid_utf8",
			Category:    "InvalidUTF8",
			Description: "Field #0 SchemaMeta containing unknown field #9 WireString with invalid UTF-8 [0xFF, 0xFE]",
			WireHex:     hex.EncodeToString(badF0UnknownStr),
		},
		{
			Name:        "submsg_depth_33_exceeded_all_tiers",
			Category:    "MaliciousDepthBomb",
			Description: "33 nested WireSubMsg layers exceeding MaxNestingDepth=32 across all schema and blind tiers",
			WireHex:     hex.EncodeToString(deepSub33),
		},
		{
			Name:        "unknown_wire_string_invalid_utf8",
			Category:    "InvalidUTF8",
			Description: "Unknown field #99 WireString containing invalid UTF-8 [0xFF, 0xFE] testing schema skip and OpaqueSplice UTF-8 validation",
			BlindOnly:   true,
			WireHex:     hex.EncodeToString(badUnknownStrUTF8),
		},
	}
}

func buildEdgeHardeningVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// Q1: SIMD UTF-8, string-array, uint32-array, and map-key boundary stress
	// Byte offsets: 15..16 = 2B "é" (C3 A9), 31..33 = 3B "€" (E2 82 AC), 63..66 = 4B "🚀" (F0 9F 9A 80)
	strStraddle := strings.Repeat("a", 15) + "é" + strings.Repeat("b", 14) + "€" + strings.Repeat("c", 29) + "🚀" + "tail!"
	uintArr := make([]uint32, 0, 35)
	for i := uint32(0); i < 32; i++ {
		if i == 31 {
			uintArr = append(uintArr, 127)
		} else {
			uintArr = append(uintArr, i)
		}
	}
	uintArr = append(uintArr, 128, 16384, math.MaxUint32)
	strArr := []string{
		"ascii-elem-0000", "ascii-elem-0001", "ascii-elem-0002", "ascii-elem-0003",
		"ascii-elem-0004", "ascii-elem-0005", "ascii-elem-0006", "ascii-elem-0007",
		"ascii-elem-0008", strings.Repeat("x", 31) + "€" + "end", "ascii-elem-0010", "",
	}
	mapEntries := map[string]uint64{
		"":              0,
		"key_01_ascii":  1,
		"key_02_ascii":  2,
		"key_03_ascii":  3,
		"key_04_ascii":  4,
		"key_05_ascii":  5,
		"key_06_ascii":  6,
		"key_07_ascii":  7,
		"key_08_ascii":  8,
		"key_🚀_utf8_09": 9,
	}
	msgSIMD := &TestAllTypes{
		F1Uint32:       127,
		F6String:       strStraddle,
		F9StringArr:    strArr,
		F10Uint32Arr:   uintArr,
		F12MapStrUint:  mapEntries,
		F20OverflowStr: strings.Repeat("Z", 65),
	}
	out = append(out, verifyAllTypesAcrossEngines(
		t,
		"simd_utf8_boundaries_straddling_16_32_64",
		"Q_EdgeCaseHardening",
		"UTF-8 multi-byte sequences straddling 16/32/64-byte SIMD boundaries, >=8 string array and map bulk-ASCII fallback, and 35-element 1B-to-9B uint32 array",
		msgSIMD,
	))

	// Q2: Valid max Protobuf field number 536870911 (9-byte Prefix-Varint tag > uint32::MAX)
	{
		wireMaxFnum := cat(
			appendTag(nil, 1, WireUint), AppendVarint(nil, 7),
			AppendVarint(nil, (uint64(536870911)<<4)|uint64(WireUint)), AppendVarint(nil, 42),
		)
		blind, err := DecodeBlind(wireMaxFnum)
		if err != nil {
			t.Fatalf("[valid_max_field_number_536870911_9byte_tag] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "valid_max_field_number_536870911_9byte_tag",
			Category:      "Q_EdgeCaseHardening",
			Description:   "Valid TestAllTypes packet with unknown field #536870911 encoded as a 9-byte Prefix-Varint tag exceeding 32 bits",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(wireMaxFnum),
			WireByteLen:   len(wireMaxFnum),
			PresentFields: inspectPresentFields(wireMaxFnum),
			ExpectedBlind: blind,
		})
	}

	// Q3: Valid 65-element WireArray(WireBoolFalse) crossing 16/32/64-byte SIMD boundaries + tail
	{
		boolBody := make([]byte, 0, 67)
		boolBody = append(boolBody, WireBoolFalse)
		boolBody = AppendVarint(boolBody, 65)
		for i := range 65 {
			boolBody = append(boolBody, byte(i&1))
		}
		wireBoolArr := cat(
			appendTag(nil, 1, WireUint), AppendVarint(nil, 1),
			appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(boolBody))), boolBody,
		)
		blind, err := DecodeBlind(wireBoolArr)
		if err != nil {
			t.Fatalf("[valid_bool_array_65_elements_simd_boundary] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "valid_bool_array_65_elements_simd_boundary",
			Category:      "Q_EdgeCaseHardening",
			Description:   "Valid 65-element WireArray(WireBoolFalse) crossing 16/32/64-byte SIMD validation boundaries with 1-byte tail",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(wireBoolArr),
			WireByteLen:   len(wireBoolArr),
			PresentFields: inspectPresentFields(wireBoolArr),
			ExpectedBlind: blind,
		})
	}

	// Q4: Single Field #0 block containing two separate Field #3 (children) maps for the same child #5 (must merge)
	{
		makeChildMeta := func(fnum uint64, name string) []byte {
			var fmap []byte
			fmap = append(fmap, WireUint, WireString)
			fmap = AppendVarint(fmap, 1)
			fmap = AppendVarint(fmap, fnum)
			fmap = AppendVarint(fmap, uint64(len(name)))
			fmap = append(fmap, name...)
			return cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap))), fmap)
		}
		makeChildrenMap := func(childField uint64, childMeta []byte) []byte {
			var cmap []byte
			cmap = append(cmap, WireUint, WireSubMsg)
			cmap = AppendVarint(cmap, 1)
			cmap = AppendVarint(cmap, childField)
			cmap = AppendVarint(cmap, uint64(len(childMeta)))
			cmap = append(cmap, childMeta...)
			return cat(appendTag(nil, 3, WireMap), AppendVarint(nil, uint64(len(cmap))), cmap)
		}
		f0Body := cat(
			makeChildrenMap(5, makeChildMeta(1, "a")),
			makeChildrenMap(5, makeChildMeta(2, "b")),
		)
		sub5 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1), appendTag(nil, 2, WireUint), AppendVarint(nil, 2))
		wireSingleBlockMerge := cat(
			appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Body))), f0Body,
			appendTag(nil, 5, WireSubMsg), AppendVarint(nil, uint64(len(sub5))), sub5,
		)
		blind, err := DecodeBlind(wireSingleBlockMerge)
		if err != nil {
			t.Fatalf("[field0_single_block_two_children_maps_merge] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "field0_single_block_two_children_maps_merge",
			Category:      "Q_EdgeCaseHardening",
			Description:   "Single Field #0 SchemaMeta with two separate Field #3 children maps targeting child #5 verifying recursive merge",
			Schema:        "ManualField0SingleBlockMerge",
			WireHex:       hex.EncodeToString(wireSingleBlockMerge),
			WireByteLen:   len(wireSingleBlockMerge),
			PresentFields: inspectPresentFields(wireSingleBlockMerge),
			ExpectedBlind: blind,
		})
	}

	// Q5: Trailing Field #0 after data fields (stream concatenation order)
	{
		var fmap []byte
		fmap = append(fmap, WireUint, WireString)
		fmap = AppendVarint(fmap, 2)
		fmap = AppendVarint(fmap, 1)
		fmap = AppendVarint(fmap, 5)
		fmap = append(fmap, "alpha"...)
		fmap = AppendVarint(fmap, 2)
		fmap = AppendVarint(fmap, 4)
		fmap = append(fmap, "beta"...)
		f0Body := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap))), fmap)
		wireTrailingF0 := cat(
			appendTag(nil, 1, WireUint), AppendVarint(nil, 10),
			appendTag(nil, 2, WireString), AppendVarint(nil, 2), []byte("hi"),
			appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Body))), f0Body,
		)
		blind, err := DecodeBlind(wireTrailingF0)
		if err != nil {
			t.Fatalf("[field0_trailing_after_data_fields] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "field0_trailing_after_data_fields",
			Category:      "Q_EdgeCaseHardening",
			Description:   "Data fields #1 and #2 appearing before a trailing Field #0 SchemaMeta verifying retroactive blind name resolution",
			Schema:        "ManualTrailingField0",
			WireHex:       hex.EncodeToString(wireTrailingF0),
			WireByteLen:   len(wireTrailingF0),
			PresentFields: inspectPresentFields(wireTrailingF0),
			ExpectedBlind: blind,
		})
	}

	// Q6: Exact MaxNestingDepth = 32 nested WireSubMsg boundary (must be accepted across all tiers)
	{
		nested := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 9))
		for range 32 {
			nested = cat(appendTag(nil, 99, WireSubMsg), AppendVarint(nil, uint64(len(nested))), nested)
		}
		wireDepth32 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1), nested)
		blind, err := DecodeBlind(wireDepth32)
		if err != nil {
			t.Fatalf("[valid_exact_depth_32_submsg] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "valid_exact_depth_32_submsg",
			Category:      "Q_EdgeCaseHardening",
			Description:   "32 nested WireSubMsg layers sitting exactly on MaxNestingDepth=32 boundary (must be accepted)",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(wireDepth32),
			WireByteLen:   len(wireDepth32),
			PresentFields: inspectPresentFields(wireDepth32),
			ExpectedBlind: blind,
		})
	}

	return out
}

func buildEdgeHardeningInvalidWireCases() []InvalidWireCase {
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// 1. 9-byte tag with upper bits set: (1<<36)|(1<<4)|WireUint (wraps to field #1 if cast to uint32 first)
	tagWrap64 := cat(
		AppendVarint(nil, (uint64(1)<<36)|(uint64(1)<<4)|uint64(WireUint)),
		AppendVarint(nil, 1),
	)

	// 2. WireString byteLen = (1<<32)+2 (wraps to 2 if cast to uint32 before bounds check)
	strLenWrap64 := cat(
		appendTag(nil, 6, WireString),
		AppendVarint(nil, (uint64(1)<<32)+2),
		[]byte("ab"),
	)

	// 3. WireArray(WireUint) count = (1<<32)+1 (wraps to 1 if cast to uint32 before bounds check)
	var arrCountWrapBody []byte
	arrCountWrapBody = append(arrCountWrapBody, WireUint)
	arrCountWrapBody = AppendVarint(arrCountWrapBody, (uint64(1)<<32)+1)
	arrCountWrapBody = AppendVarint(arrCountWrapBody, 1)
	arrCountWrap64 := cat(
		appendTag(nil, 10, WireArray),
		AppendVarint(nil, uint64(len(arrCountWrapBody))),
		arrCountWrapBody,
	)

	// 4. Invalid UTF-8 surrogate at SIMD offset 15 (straddling 16B boundary)
	badUTF8Off15 := cat(
		[]byte(strings.Repeat("a", 15)),
		[]byte{0xED, 0xA0, 0x80},
		[]byte(strings.Repeat("b", 16)),
	)
	pktUTF8Off15 := cat(appendTag(nil, 6, WireString), AppendVarint(nil, uint64(len(badUTF8Off15))), badUTF8Off15)

	// 5. Invalid UTF-8 >U+10FFFF at SIMD offset 31 (straddling 32B AVX2 boundary)
	badUTF8Off31 := cat(
		[]byte(strings.Repeat("a", 31)),
		[]byte{0xF4, 0x90, 0x80, 0x80},
		[]byte(strings.Repeat("b", 32)),
	)
	pktUTF8Off31 := cat(appendTag(nil, 6, WireString), AppendVarint(nil, uint64(len(badUTF8Off31))), badUTF8Off31)

	// 6. Invalid UTF-8 truncated 3-byte sequence right after 64-byte ASCII prefix
	badUTF8Off64 := cat(
		[]byte(strings.Repeat("a", 64)),
		[]byte{0xE2, 0x82},
	)
	pktUTF8Off64 := cat(appendTag(nil, 6, WireString), AppendVarint(nil, uint64(len(badUTF8Off64))), badUTF8Off64)

	// 7. WireArray(WireString) with >=8 elements (>64B) where element 9 has overlong UTF-8 [0xC0, 0x80]
	var strArrBadBody []byte
	strArrBadBody = append(strArrBadBody, WireString)
	strArrBadBody = AppendVarint(strArrBadBody, 10)
	for range 9 {
		s := "valid-ascii-elem"
		strArrBadBody = AppendVarint(strArrBadBody, uint64(len(s)))
		strArrBadBody = append(strArrBadBody, s...)
	}
	badElem := []byte{'o', 'k', 0xC0, 0x80}
	strArrBadBody = AppendVarint(strArrBadBody, uint64(len(badElem)))
	strArrBadBody = append(strArrBadBody, badElem...)
	pktStrArrBad := cat(appendTag(nil, 9, WireArray), AppendVarint(nil, uint64(len(strArrBadBody))), strArrBadBody)

	// 8. WireMap(WireString, WireUint) with >=8 entries (>64B) where entry 9 key has surrogate [0xED, 0xA0, 0x80]
	var mapBadBody []byte
	mapBadBody = append(mapBadBody, WireString, WireUint)
	mapBadBody = AppendVarint(mapBadBody, 10)
	for i := range 9 {
		k := fmt.Sprintf("ascii_key_%02d", i)
		mapBadBody = AppendVarint(mapBadBody, uint64(len(k)))
		mapBadBody = append(mapBadBody, k...)
		mapBadBody = AppendVarint(mapBadBody, uint64(i))
	}
	badKey := []byte{'b', 'a', 'd', '_', 0xED, 0xA0, 0x80}
	mapBadBody = AppendVarint(mapBadBody, uint64(len(badKey)))
	mapBadBody = append(mapBadBody, badKey...)
	mapBadBody = AppendVarint(mapBadBody, 9)
	pktMapBad := cat(appendTag(nil, 12, WireMap), AppendVarint(nil, uint64(len(mapBadBody))), mapBadBody)

	// 9. Duplicate Field #6 WireString where first occurrence has invalid UTF-8 [0xFF, 0xFE] and second is valid "ok"
	pktDupBadUTF8 := cat(
		appendTag(nil, 6, WireString), AppendVarint(nil, 2), []byte{0xFF, 0xFE},
		appendTag(nil, 6, WireString), AppendVarint(nil, 2), []byte("ok"),
	)

	// 10. 65-element WireArray(WireBoolFalse) where first 64 bytes are valid and tail byte 64 is 0x02
	boolBadBody := make([]byte, 0, 67)
	boolBadBody = append(boolBadBody, WireBoolFalse)
	boolBadBody = AppendVarint(boolBadBody, 65)
	for i := range 64 {
		boolBadBody = append(boolBadBody, byte(i&1))
	}
	boolBadBody = append(boolBadBody, 0x02)
	pktBoolBad64 := cat(appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(boolBadBody))), boolBadBody)

	// 11. 33-element WireArray(WireUint): 32 valid 1-byte varints + reserved byte 0x08 at element 32
	var uintBad32Body []byte
	uintBad32Body = append(uintBad32Body, WireUint)
	uintBad32Body = AppendVarint(uintBad32Body, 33)
	for i := uint64(0); i < 32; i++ {
		uintBad32Body = AppendVarint(uintBad32Body, i)
	}
	uintBad32Body = append(uintBad32Body, 0x08)
	pktUintBad32 := cat(appendTag(nil, 10, WireArray), AppendVarint(nil, uint64(len(uintBad32Body))), uintBad32Body)

	// 12. 32-element WireArray(WireUint) with 1 trailing byte inside byteLen after 32 valid 1-byte varints
	var uintTrail32Body []byte
	uintTrail32Body = append(uintTrail32Body, WireUint)
	uintTrail32Body = AppendVarint(uintTrail32Body, 32)
	for i := uint64(0); i < 32; i++ {
		uintTrail32Body = AppendVarint(uintTrail32Body, i)
	}
	uintTrail32Body = append(uintTrail32Body, 0x01)
	pktUintTrail32 := cat(appendTag(nil, 10, WireArray), AppendVarint(nil, uint64(len(uintTrail32Body))), uintTrail32Body)

	// 13. WireMap(WireUint, WireBoolFalse) with invalid bool VALUE byte 0x02
	var mapBoolValBody []byte
	mapBoolValBody = append(mapBoolValBody, WireUint, WireBoolFalse)
	mapBoolValBody = AppendVarint(mapBoolValBody, 1)
	mapBoolValBody = AppendVarint(mapBoolValBody, 1)
	mapBoolValBody = append(mapBoolValBody, 0x02)
	pktMapBoolVal := cat(appendTag(nil, 99, WireMap), AppendVarint(nil, uint64(len(mapBoolValBody))), mapBoolValBody)

	// 14. Mixed container nesting depth 33 (11 cycles of SubMsg -> Array(Map) -> Map(Uint, SubMsg) = 33 containers)
	mixed := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 7))
	for range 11 {
		// Wrap inner SubMsg payload into a WireMap(WireUint -> WireSubMsg) body
		var mBody []byte
		mBody = append(mBody, WireUint, WireSubMsg)
		mBody = AppendVarint(mBody, 1)
		mBody = AppendVarint(mBody, 1)
		mBody = AppendVarint(mBody, uint64(len(mixed)))
		mBody = append(mBody, mixed...)
		// Wrap that WireMap into a WireArray(WireMap) body
		var aBody []byte
		aBody = append(aBody, WireMap)
		aBody = AppendVarint(aBody, 1)
		aBody = AppendVarint(aBody, uint64(len(mBody)))
		aBody = append(aBody, mBody...)
		// Put that WireArray as field #99 inside a WireSubMsg payload
		mixed = cat(appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(aBody))), aBody)
	}
	pktMixedDepth33 := cat(appendTag(nil, 99, WireSubMsg), AppendVarint(nil, uint64(len(mixed))), mixed)

	// 15. Field #0 SchemaMeta with wrong wire type (WireUint) on field #1 (type_name)
	f0WrongTypeNameBody := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1))
	pktF0WrongTypeName := cat(
		appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0WrongTypeNameBody))), f0WrongTypeNameBody,
		appendTag(nil, 1, WireUint), AppendVarint(nil, 1),
	)

	// 16. Field #0 SchemaMeta containing a nested Field #0
	f0NestedBody := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, 0))
	pktF0Nested := cat(
		appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0NestedBody))), f0NestedBody,
		appendTag(nil, 1, WireUint), AppendVarint(nil, 1),
	)

	return []InvalidWireCase{
		{
			Name:        "invalid_tag_64bit_upper_bits_wraparound",
			Category:    "TruncatedTag",
			Description: "9-byte Prefix-Varint tag (1<<36)|(1<<4)|WireUint wrapping to field #1 if cast to uint32 before >536870911 check",
			WireHex:     hex.EncodeToString(tagWrap64),
		},
		{
			Name:        "invalid_string_len_64bit_wraparound",
			Category:    "LengthOutOfBounds",
			Description: "Field #6 WireString with 9-byte byteLen=(1<<32)+2 wrapping to 2 if narrowed to uint32 before bounds check",
			WireHex:     hex.EncodeToString(strLenWrap64),
		},
		{
			Name:        "invalid_array_count_64bit_wraparound",
			Category:    "CorruptWireArray",
			Description: "Field #10 WireArray(WireUint) with 9-byte count=(1<<32)+1 wrapping to 1 if narrowed to uint32 before bounds check",
			WireHex:     hex.EncodeToString(arrCountWrap64),
		},
		{
			Name:        "invalid_utf8_simd_offset_15_surrogate",
			Category:    "InvalidUTF8",
			Description: "Field #6 WireString with UTF-16 surrogate [0xED,0xA0,0x80] straddling the 16-byte SIMD lane boundary at offset 15",
			WireHex:     hex.EncodeToString(pktUTF8Off15),
		},
		{
			Name:        "invalid_utf8_simd_offset_31_above_max",
			Category:    "InvalidUTF8",
			Description: "Field #6 WireString with >U+10FFFF [0xF4,0x90,0x80,0x80] straddling the 32-byte SIMD lane boundary at offset 31",
			WireHex:     hex.EncodeToString(pktUTF8Off31),
		},
		{
			Name:        "invalid_utf8_simd_offset_64_tail_truncated",
			Category:    "InvalidUTF8",
			Description: "Field #6 WireString with 64 ASCII bytes followed by truncated 3-byte UTF-8 sequence [0xE2,0x82] in the SIMD tail",
			WireHex:     hex.EncodeToString(pktUTF8Off64),
		},
		{
			Name:        "invalid_utf8_simd_string_array_past_64b",
			Category:    "InvalidUTF8",
			Description: "Field #9 WireArray(WireString) with 10 elements (>64B) where element 9 contains overlong UTF-8 [0xC0,0x80]",
			WireHex:     hex.EncodeToString(pktStrArrBad),
		},
		{
			Name:        "invalid_utf8_simd_map_key_past_64b",
			Category:    "InvalidUTF8",
			Description: "Field #12 WireMap(WireString,WireUint) with 10 entries (>64B) where entry 9 key contains surrogate [0xED,0xA0,0x80]",
			WireHex:     hex.EncodeToString(pktMapBad),
		},
		{
			Name:        "invalid_utf8_overwritten_duplicate_string",
			Category:    "InvalidUTF8",
			Description: "Duplicate Field #6 WireString where first occurrence has invalid UTF-8 [0xFF,0xFE] and second is valid 'ok'",
			WireHex:     hex.EncodeToString(pktDupBadUTF8),
		},
		{
			Name:        "invalid_bool_array_simd_offset_64_byte_0x02",
			Category:    "CorruptWireArray",
			Description: "65-element WireArray(WireBoolFalse) with 64 valid bytes followed by invalid bool byte 0x02 in the SIMD tail",
			WireHex:     hex.EncodeToString(pktBoolBad64),
		},
		{
			Name:        "invalid_uint32_array_simd_offset_32_reserved_0x08",
			Category:    "CorruptWireArray",
			Description: "33-element WireArray(WireUint) with 32 valid 1-byte varints followed by reserved Prefix-Varint byte 0x08 at element 32",
			WireHex:     hex.EncodeToString(pktUintBad32),
		},
		{
			Name:        "invalid_uint32_array_simd_trailing_byte",
			Category:    "CorruptWireArray",
			Description: "32-element WireArray(WireUint) with 32 valid 1-byte varints plus 1 trailing byte inside byteLen",
			WireHex:     hex.EncodeToString(pktUintTrail32),
		},
		{
			Name:        "invalid_map_bool_value_byte_0x02",
			Category:    "CorruptWireMap",
			Description: "WireMap(WireUint,WireBoolFalse) containing an invalid bool value byte 0x02",
			WireHex:     hex.EncodeToString(pktMapBoolVal),
		},
		{
			Name:        "invalid_mixed_container_depth_33",
			Category:    "MaliciousDepthBomb",
			Description: "Mixed SubMsg/Array/Map nesting reaching combined depth 33 (> MaxNestingDepth=32) while each kind alone is <=11",
			WireHex:     hex.EncodeToString(pktMixedDepth33),
		},
		{
			Name:        "invalid_field0_wrong_wire_type_on_type_name",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta with field #1 (type_name) encoded as WireUint instead of WireString",
			WireHex:     hex.EncodeToString(pktF0WrongTypeName),
		},
		{
			Name:        "invalid_field0_nested_field0",
			Category:    "CorruptField0",
			Description: "Field #0 SchemaMeta containing a forbidden nested Field #0 inside its body",
			WireHex:     hex.EncodeToString(pktF0Nested),
		},
	}
}

func buildRound2HardeningVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	le32 := func(v uint32) []byte {
		var b [4]byte
		b[0] = byte(v)
		b[1] = byte(v >> 8)
		b[2] = byte(v >> 16)
		b[3] = byte(v >> 24)
		return b[:]
	}
	le64 := func(v uint64) []byte {
		var b [8]byte
		for i := range 8 {
			b[i] = byte(v >> (8 * i))
		}
		return b[:]
	}

	// R1: Overlong 2-byte and 9-byte Field #0 tags + empty type_name preservation
	{
		var fmap1 []byte
		fmap1 = append(fmap1, WireUint, WireString)
		fmap1 = AppendVarint(fmap1, 1)
		fmap1 = AppendVarint(fmap1, 1)
		fmap1 = AppendVarint(fmap1, 1)
		fmap1 = append(fmap1, 'a')
		f0Body1 := cat(
			appendTag(nil, 1, WireString), AppendVarint(nil, 8), []byte("Overlong"),
			appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap1))), fmap1,
		)

		var fmap2 []byte
		fmap2 = append(fmap2, WireUint, WireString)
		fmap2 = AppendVarint(fmap2, 1)
		fmap2 = AppendVarint(fmap2, 2)
		fmap2 = AppendVarint(fmap2, 1)
		fmap2 = append(fmap2, 'b')
		f0Body2 := cat(
			appendTag(nil, 1, WireString), AppendVarint(nil, 0), // empty type_name must NOT erase "Overlong"
			appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap2))), fmap2,
		)

		tag2B := []byte{(WireSubMsg << 2) | 2, 0x00} // overlong 2-byte Field #0 tag (0x32, 0x00)
		tag9B := []byte{0x00, WireSubMsg, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
		wireOverlongF0 := cat(
			tag2B, AppendVarint(nil, uint64(len(f0Body1))), f0Body1,
			tag9B, AppendVarint(nil, uint64(len(f0Body2))), f0Body2,
			appendTag(nil, 1, WireUint), AppendVarint(nil, 7),
			appendTag(nil, 2, WireString), AppendVarint(nil, 2), []byte("ok"),
		)
		blind, err := DecodeBlind(wireOverlongF0)
		if err != nil {
			t.Fatalf("[overlong_field0_tag_2b_and_9b] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "overlong_field0_tag_2b_and_9b",
			Category:      "R_Round2Hardening",
			Description:   "Overlong 2-byte and 9-byte Field #0 tags with empty second type_name preserving earlier schema names",
			Schema:        "ManualOverlongField0",
			WireHex:       hex.EncodeToString(wireOverlongF0),
			WireByteLen:   len(wireOverlongF0),
			PresentFields: inspectPresentFields(wireOverlongF0),
			ExpectedBlind: blind,
		})
	}

	// R2: All 8 valid WireMap key types with extreme signed/unsigned values
	{
		wrapMap := func(fnum uint16, kwt, vwt uint8, count uint64, entries []byte) []byte {
			body := cat([]byte{kwt, vwt}, AppendVarint(nil, count), entries)
			return cat(appendTag(nil, fnum, WireMap), AppendVarint(nil, uint64(len(body))), body)
		}
		wireAll8Maps := cat(
			// #1: WireUint -> WireUint (0 and uint64_max)
			wrapMap(1, WireUint, WireUint, 2, cat(
				AppendVarint(nil, 0), AppendVarint(nil, 1),
				AppendVarint(nil, math.MaxUint64), AppendVarint(nil, 2),
			)),
			// #2: WireSint -> WireUint (int64_min and int64_max)
			wrapMap(2, WireSint, WireUint, 2, cat(
				AppendVarint(nil, EncodeZigZag(math.MinInt64)), AppendVarint(nil, 3),
				AppendVarint(nil, EncodeZigZag(math.MaxInt64)), AppendVarint(nil, 4),
			)),
			// #3: WireBoolFalse -> WireUint (false, true)
			wrapMap(3, WireBoolFalse, WireUint, 2, cat(
				[]byte{0x00}, AppendVarint(nil, 5),
				[]byte{0x01}, AppendVarint(nil, 6),
			)),
			// #4: WireFixed32 -> WireUint (0xFFFFFFFF unsigned = 4294967295)
			wrapMap(4, WireFixed32, WireUint, 1, cat(
				le32(0xFFFFFFFF), AppendVarint(nil, 7),
			)),
			// #5: WireSfixed32 -> WireUint (-1 and int32_min)
			wrapMap(5, WireSfixed32, WireUint, 2, cat(
				le32(0xFFFFFFFF), AppendVarint(nil, 8),
				le32(0x80000000), AppendVarint(nil, 9),
			)),
			// #6: WireFixed64 -> WireUint (uint64_max unsigned)
			wrapMap(6, WireFixed64, WireUint, 1, cat(
				le64(math.MaxUint64), AppendVarint(nil, 10),
			)),
			// #7: WireSfixed64 -> WireUint (int64_min and -1)
			wrapMap(7, WireSfixed64, WireUint, 2, cat(
				le64(0x8000000000000000), AppendVarint(nil, 11),
				le64(0xFFFFFFFFFFFFFFFF), AppendVarint(nil, 12),
			)),
			// #8: WireString -> WireUint (empty string and "k")
			wrapMap(8, WireString, WireUint, 2, cat(
				AppendVarint(nil, 0), AppendVarint(nil, 13),
				AppendVarint(nil, 1), []byte("k"), AppendVarint(nil, 14),
			)),
		)
		blind, err := DecodeBlind(wireAll8Maps)
		if err != nil {
			t.Fatalf("[blind_all_8_map_key_types_extremes] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "blind_all_8_map_key_types_extremes",
			Category:      "R_Round2Hardening",
			Description:   "All 8 valid WireMap key wire types with extreme signed and unsigned 32/64-bit boundaries",
			Schema:        "ManualAll8MapKeys",
			WireHex:       hex.EncodeToString(wireAll8Maps),
			WireByteLen:   len(wireAll8Maps),
			PresentFields: inspectPresentFields(wireAll8Maps),
			ExpectedBlind: blind,
		})
	}

	// R3: JSON control-character escaping (\x00..\x1f, quote, backslash) in values, map keys, and Field #0 names
	{
		ctrlName := "f\"\\\n\t\x00\x1f"
		ctrlVal := "v\x00\x08\x0c\n\r\t\x1f\"\\"
		var fmap []byte
		fmap = append(fmap, WireUint, WireString)
		fmap = AppendVarint(fmap, 1)
		fmap = AppendVarint(fmap, 1)
		fmap = AppendVarint(fmap, uint64(len(ctrlName)))
		fmap = append(fmap, ctrlName...)
		f0Body := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap))), fmap)

		var mBody []byte
		mBody = append(mBody, WireString, WireString)
		mBody = AppendVarint(mBody, 1)
		mBody = AppendVarint(mBody, uint64(len(ctrlName)))
		mBody = append(mBody, ctrlName...)
		mBody = AppendVarint(mBody, uint64(len(ctrlVal)))
		mBody = append(mBody, ctrlVal...)

		wireCtrl := cat(
			appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Body))), f0Body,
			appendTag(nil, 1, WireString), AppendVarint(nil, uint64(len(ctrlVal))), []byte(ctrlVal),
			appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(mBody))), mBody,
		)
		blind, err := DecodeBlind(wireCtrl)
		if err != nil {
			t.Fatalf("[blind_json_control_chars_and_field0_escaping] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "blind_json_control_chars_and_field0_escaping",
			Category:      "R_Round2Hardening",
			Description:   "RFC 8259 control characters, quotes, and backslashes in WireString values, WireMap keys, and Field #0 names",
			Schema:        "ManualJsonEscaping",
			WireHex:       hex.EncodeToString(wireCtrl),
			WireByteLen:   len(wireCtrl),
			PresentFields: inspectPresentFields(wireCtrl),
			ExpectedBlind: blind,
		})
	}

	// R4: Decimal float formatting inside [1e-6, 1e21) (1e-5, 1e16), canonical -0, and unsigned Fixed32/Fixed64 arrays
	{
		f32ArrBody := cat([]byte{WireFixed32}, AppendVarint(nil, 1), le32(0xFFFFFFFF))
		f64ArrBody := cat([]byte{WireFixed64}, AppendVarint(nil, 1), le64(math.MaxUint64))
		wireFloatThresh := cat(
			appendTag(nil, 1, WireFloat64), le64(math.Float64bits(1e-5)),
			appendTag(nil, 2, WireFloat32), le32(math.Float32bits(1e-5)),
			appendTag(nil, 3, WireFloat64), le64(math.Float64bits(1e16)),
			appendTag(nil, 4, WireFloat64), le64(math.Float64bits(math.Copysign(0, -1))),
			appendTag(nil, 5, WireArray), AppendVarint(nil, uint64(len(f32ArrBody))), f32ArrBody,
			appendTag(nil, 6, WireArray), AppendVarint(nil, uint64(len(f64ArrBody))), f64ArrBody,
		)
		blind, err := DecodeBlind(wireFloatThresh)
		if err != nil {
			t.Fatalf("[blind_float_decimal_threshold_1e_minus_5] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "blind_float_decimal_threshold_1e_minus_5",
			Category:      "R_Round2Hardening",
			Description:   "Blind JSON decimal formatting for 1e-5 and 1e16 inside [1e-6, 1e21), canonical -0, and unsigned Fixed32/Fixed64 arrays",
			Schema:        "ManualFloatThreshold",
			WireHex:       hex.EncodeToString(wireFloatThresh),
			WireByteLen:   len(wireFloatThresh),
			PresentFields: inspectPresentFields(wireFloatThresh),
			ExpectedBlind: blind,
		})
	}

	// R5: Empty (count=0) WireArray(WireExtended) and WireMap(WireString, WireExtended)
	{
		arrExt0 := []byte{WireExtended, 0x01} // elemWT=15, count=0
		mapExt0 := []byte{WireString, WireExtended, 0x01}
		wireEmptyExt := cat(
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(arrExt0))), arrExt0,
			appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(mapExt0))), mapExt0,
		)
		blind, err := DecodeBlind(wireEmptyExt)
		if err != nil {
			t.Fatalf("[blind_empty_extended_containers] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "blind_empty_extended_containers",
			Category:      "R_Round2Hardening",
			Description:   "Empty (count=0) WireArray(WireExtended) and WireMap(WireString, WireExtended) decoding cleanly as [] and {}",
			Schema:        "ManualEmptyExtendedContainers",
			WireHex:       hex.EncodeToString(wireEmptyExt),
			WireByteLen:   len(wireEmptyExt),
			PresentFields: inspectPresentFields(wireEmptyExt),
			ExpectedBlind: blind,
		})
	}

	// R6: WireMap(WireString, WireSubMsg) with duplicate key must REPLACE entire submessage value (not merge)
	{
		sub1 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1), appendTag(nil, 2, WireString), AppendVarint(nil, 5), []byte("stale"))
		sub2 := cat(appendTag(nil, 2, WireString), AppendVarint(nil, 5), []byte("fresh"))
		var mBody []byte
		mBody = append(mBody, WireString, WireSubMsg)
		mBody = AppendVarint(mBody, 2)
		mBody = AppendVarint(mBody, 1)
		mBody = append(mBody, 'k')
		mBody = AppendVarint(mBody, uint64(len(sub1)))
		mBody = append(mBody, sub1...)
		mBody = AppendVarint(mBody, 1)
		mBody = append(mBody, 'k')
		mBody = AppendVarint(mBody, uint64(len(sub2)))
		mBody = append(mBody, sub2...)
		wireDupSubMap := cat(appendTag(nil, 1, WireMap), AppendVarint(nil, uint64(len(mBody))), mBody)
		blind, err := DecodeBlind(wireDupSubMap)
		if err != nil {
			t.Fatalf("[wire_map_submsg_dup_key_replaces_not_merges] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "wire_map_submsg_dup_key_replaces_not_merges",
			Category:      "R_Round2Hardening",
			Description:   "Duplicate key inside WireMap(WireString, WireSubMsg) verifying full value replacement rather than submessage merge",
			Schema:        "ManualMapSubMsgDupKey",
			WireHex:       hex.EncodeToString(wireDupSubMap),
			WireByteLen:   len(wireDupSubMap),
			PresentFields: inspectPresentFields(wireDupSubMap),
			ExpectedBlind: blind,
		})
	}

	// R7: Empty WireArray and WireMap (count=0) concatenated AFTER non-empty occurrences on TestAllTypes (all 4 tiers)
	{
		base, err := MarshalDeterministic(&TestAllTypes{
			F1Uint32:      5,
			F9StringArr:   []string{"a", "b"},
			F10Uint32Arr:  []uint32{1, 2},
			F11SubMsgArr:  []AllTypesSubMsg{{ID: 1, Label: "x"}},
			F12MapStrUint: map[string]uint64{"a": 1},
		})
		if err != nil {
			t.Fatalf("[empty_containers_concat_after_nonempty] Marshal failed: %v", err)
		}
		wireConcatEmpty := cat(
			base,
			appendTag(nil, 9, WireArray), AppendVarint(nil, 2), []byte{WireString, 0x01},
			appendTag(nil, 10, WireArray), AppendVarint(nil, 2), []byte{WireUint, 0x01},
			appendTag(nil, 11, WireArray), AppendVarint(nil, 2), []byte{WireSubMsg, 0x01},
			appendTag(nil, 12, WireMap), AppendVarint(nil, 3), []byte{WireString, WireUint, 0x01},
		)
		blind, err := DecodeBlind(wireConcatEmpty)
		if err != nil {
			t.Fatalf("[empty_containers_concat_after_nonempty] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "empty_containers_concat_after_nonempty",
			Category:      "R_Round2Hardening",
			Description:   "Empty (count=0) WireArray and WireMap concatenated after non-empty occurrences verifying earlier entries are preserved",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(wireConcatEmpty),
			WireByteLen:   len(wireConcatEmpty),
			PresentFields: inspectPresentFields(wireConcatEmpty),
			ExpectedBlind: blind,
		})
	}

	// R8: Nested WireSubMsg concatenated twice where segment 1 has Field #0 and segment 2 has data fields
	{
		var fmap []byte
		fmap = append(fmap, WireUint, WireString)
		fmap = AppendVarint(fmap, 1)
		fmap = AppendVarint(fmap, 1)
		fmap = AppendVarint(fmap, 5)
		fmap = append(fmap, "alpha"...)
		f0Body := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, uint64(len(fmap))), fmap)
		seg1 := cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Body))), f0Body)
		seg2 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 42))
		wireNestedF0 := cat(
			appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(seg1))), seg1,
			appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(seg2))), seg2,
		)
		blind, err := DecodeBlind(wireNestedF0)
		if err != nil {
			t.Fatalf("[nested_submsg_concat_field0_then_data] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "nested_submsg_concat_field0_then_data",
			Category:      "R_Round2Hardening",
			Description:   "Concatenated nested WireSubMsg where segment 1 carries Field #0 and segment 2 carries data resolved by segment 1 schema",
			Schema:        "ManualNestedConcatF0",
			WireHex:       hex.EncodeToString(wireNestedF0),
			WireByteLen:   len(wireNestedF0),
			PresentFields: inspectPresentFields(wireNestedF0),
			ExpectedBlind: blind,
		})
	}

	// R9: Concatenated F8SubMsg + duplicate keys inside F12MapStrUint + empty string/submsg array elements (all 4 tiers)
	{
		subSeg1 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 10), appendTag(nil, 2, WireString), AppendVarint(nil, 2), []byte("s1"))
		subSeg2 := cat(appendTag(nil, 2, WireString), AppendVarint(nil, 2), []byte("s2"), appendTag(nil, 3, WireBoolTrue))
		var dupMapBody []byte
		dupMapBody = append(dupMapBody, WireString, WireUint)
		dupMapBody = AppendVarint(dupMapBody, 3)
		dupMapBody = AppendVarint(dupMapBody, 3)
		dupMapBody = append(dupMapBody, "dup"...)
		dupMapBody = AppendVarint(dupMapBody, 1)
		dupMapBody = AppendVarint(dupMapBody, 4)
		dupMapBody = append(dupMapBody, "keep"...)
		dupMapBody = AppendVarint(dupMapBody, 2)
		dupMapBody = AppendVarint(dupMapBody, 3)
		dupMapBody = append(dupMapBody, "dup"...)
		dupMapBody = AppendVarint(dupMapBody, 99)

		var strArrBody []byte
		strArrBody = append(strArrBody, WireString)
		strArrBody = AppendVarint(strArrBody, 3)
		strArrBody = AppendVarint(strArrBody, 0)
		strArrBody = AppendVarint(strArrBody, 1)
		strArrBody = append(strArrBody, 'x')
		strArrBody = AppendVarint(strArrBody, 0)

		midSub := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 7), appendTag(nil, 2, WireString), AppendVarint(nil, 3), []byte("mid"))
		var subArrBody []byte
		subArrBody = append(subArrBody, WireSubMsg)
		subArrBody = AppendVarint(subArrBody, 3)
		subArrBody = AppendVarint(subArrBody, 0)
		subArrBody = AppendVarint(subArrBody, uint64(len(midSub)))
		subArrBody = append(subArrBody, midSub...)
		subArrBody = AppendVarint(subArrBody, 0)

		wireMix := cat(
			appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(subSeg1))), subSeg1,
			appendTag(nil, 9, WireArray), AppendVarint(nil, uint64(len(strArrBody))), strArrBody,
			appendTag(nil, 11, WireArray), AppendVarint(nil, uint64(len(subArrBody))), subArrBody,
			appendTag(nil, 12, WireMap), AppendVarint(nil, uint64(len(dupMapBody))), dupMapBody,
			appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(subSeg2))), subSeg2,
		)
		blind, err := DecodeBlind(wireMix)
		if err != nil {
			t.Fatalf("[concat_submsg_and_dup_map_keys_all_tiers] DecodeBlind failed: %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "concat_submsg_and_dup_map_keys_all_tiers",
			Category:      "R_Round2Hardening",
			Description:   "Concatenated F8SubMsg, duplicate F12MapStrUint keys, and interspersed empty elements in string and submessage arrays",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(wireMix),
			WireByteLen:   len(wireMix),
			PresentFields: inspectPresentFields(wireMix),
			ExpectedBlind: blind,
		})
	}

	return out
}

func buildRound2InvalidWireCases() []InvalidWireCase {
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// 1. WireSubMsg segment boundary smuggling: two F8SubMsg segments (0x21 + 0x55) that fuse into valid field #1 = 42 if not validated independently
	smuggle := cat(
		appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 1), []byte{0x21},
		appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 1), []byte{0x55},
	)

	// 2. WireArray(WireExtended) with count=1 and ByteLen=0 element (missing 1B ExtType)
	arrExtZeroBody := []byte{WireExtended, 0x03, 0x01} // elemWT=15, count=1, elem ByteLen=0
	pktArrExtZero := cat(appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(arrExtZeroBody))), arrExtZeroBody)

	// 3. WireMap(WireUint, WireExtended) with count=1 and ByteLen=0 value
	mapExtZeroBody := []byte{WireUint, WireExtended, 0x03, 0x03, 0x01}
	pktMapExtZero := cat(appendTag(nil, 99, WireMap), AppendVarint(nil, uint64(len(mapExtZeroBody))), mapExtZeroBody)

	// 4. F11SubMsgArr with 2 valid elements followed by element 2 containing surrogate UTF-8
	elemOk1 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1), appendTag(nil, 2, WireString), AppendVarint(nil, 1), []byte("a"))
	elemOk2 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 2), appendTag(nil, 2, WireString), AppendVarint(nil, 1), []byte("b"))
	elemBad3 := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 3), appendTag(nil, 2, WireString), AppendVarint(nil, 3), []byte{0xED, 0xA0, 0x80})
	var subArrBad3 []byte
	subArrBad3 = append(subArrBad3, WireSubMsg)
	subArrBad3 = AppendVarint(subArrBad3, 3)
	subArrBad3 = AppendVarint(subArrBad3, uint64(len(elemOk1)))
	subArrBad3 = append(subArrBad3, elemOk1...)
	subArrBad3 = AppendVarint(subArrBad3, uint64(len(elemOk2)))
	subArrBad3 = append(subArrBad3, elemOk2...)
	subArrBad3 = AppendVarint(subArrBad3, uint64(len(elemBad3)))
	subArrBad3 = append(subArrBad3, elemBad3...)
	pktSubArrBad3 := cat(appendTag(nil, 11, WireArray), AppendVarint(nil, uint64(len(subArrBad3))), subArrBad3)

	// 5. Unknown WireMap(WireString, WireSubMsg) where entry 1 value submsg has a truncated 2-byte varint
	valOk := cat(appendTag(nil, 1, WireUint), AppendVarint(nil, 1))
	valBad := []byte{0x21, 0x02}
	var mapSubBadBody []byte
	mapSubBadBody = append(mapSubBadBody, WireString, WireSubMsg)
	mapSubBadBody = AppendVarint(mapSubBadBody, 2)
	mapSubBadBody = AppendVarint(mapSubBadBody, 1)
	mapSubBadBody = append(mapSubBadBody, 'a')
	mapSubBadBody = AppendVarint(mapSubBadBody, uint64(len(valOk)))
	mapSubBadBody = append(mapSubBadBody, valOk...)
	mapSubBadBody = AppendVarint(mapSubBadBody, 1)
	mapSubBadBody = append(mapSubBadBody, 'b')
	mapSubBadBody = AppendVarint(mapSubBadBody, uint64(len(valBad)))
	mapSubBadBody = append(mapSubBadBody, valBad...)
	pktMapSubBad := cat(appendTag(nil, 99, WireMap), AppendVarint(nil, uint64(len(mapSubBadBody))), mapSubBadBody)

	// 6. Overlong 2-byte Field #0 tag with wrong wire type WireUint (0x02, 0x00) + value 0 + valid Field #1
	pktOverlongF0WrongWT := cat([]byte{0x02, 0x00, 0x01}, appendTag(nil, 1, WireUint), AppendVarint(nil, 42))

	return []InvalidWireCase{
		{
			Name:        "invalid_submsg_segment_boundary_smuggling",
			Category:    "CorruptSubMsg",
			Description: "Two F8SubMsg segments [0x21] and [0x55] that fuse into valid field #1=42 if not validated independently per segment",
			WireHex:     hex.EncodeToString(smuggle),
		},
		{
			Name:        "invalid_wire_array_extended_zero_len_element",
			Category:    "CorruptWireExtended",
			Description: "WireArray(WireExtended) with count=1 and element ByteLen=0 (missing mandatory 1-byte ExtType)",
			WireHex:     hex.EncodeToString(pktArrExtZero),
		},
		{
			Name:        "invalid_wire_map_extended_zero_len_value",
			Category:    "CorruptWireExtended",
			Description: "WireMap(WireUint, WireExtended) with count=1 and value ByteLen=0 (missing mandatory 1-byte ExtType)",
			WireHex:     hex.EncodeToString(pktMapExtZero),
		},
		{
			Name:        "invalid_submsg_array_elem2_bad_utf8",
			Category:    "InvalidUTF8",
			Description: "F11SubMsgArr with 2 valid elements followed by element 2 containing surrogate UTF-8 [0xED,0xA0,0x80]",
			WireHex:     hex.EncodeToString(pktSubArrBad3),
		},
		{
			Name:        "invalid_map_submsg_val_truncated",
			Category:    "CorruptSubMsg",
			Description: "WireMap(WireString, WireSubMsg) where entry 0 is valid and entry 1 value submessage has a truncated varint",
			WireHex:     hex.EncodeToString(pktMapSubBad),
		},
		{
			Name:        "invalid_overlong_field0_wrong_wire_type",
			Category:    "CorruptField0",
			Description: "Overlong 2-byte Field #0 tag (0x02,0x00) with wrong wire type WireUint before valid Field #1",
			WireHex:     hex.EncodeToString(pktOverlongF0WrongWT),
		},
	}
}

func buildSecurityAuditVectors(t *testing.T) []ConformanceVector {
	t.Helper()
	var out []ConformanceVector
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}

	// S1: Strings of lengths 9..64 with ASCII edges [0..3] / [len-4..len-1] and
	// non-ASCII UTF-8 strictly inside middle positions [4..len-5] (catches SWAR
	// narrow/widen overlap bugs missing upper length bounds).
	out = append(out, verifyAllTypesAcrossEngines(t,
		"audit_s_middle_non_ascii_strings_9_to_64", "S_SecurityAudit",
		"Strings of lengths 9, 12, 15, 16, 20, 32, and 64 with ASCII prefix/suffix and non-ASCII UTF-8 in middle positions [4..len-5]",
		&TestAllTypes{
			F6String: "abcdéwxyz",
			F8SubMsg: &AllTypesSubMsg{ID: 9, Label: "abcd中wxyz1234", Flag: true, Score: -9},
			F9StringArr: []string{
				"abcdéwxyz",
				"abcdé123wxyz",
				"abcdé123456wxyz",
				"abcd🚀1234wxyz",
				"abcd1234é567890123456789wxyz",
				"abcd12345678901234567890123456é89012345678901234567890123456wxyz",
			},
			F11SubMsgArr: []AllTypesSubMsg{
				{ID: 1, Label: "abcdéwxyz"},
				{ID: 2, Label: "abcd1234🚀5678wxyz"},
			},
			F12MapStrUint: map[string]uint64{
				"abcdéwxyz":        9,
				"abcd中1234567wxyz": 16,
			},
			F20OverflowStr: "abcd1234567890é1234567890wxyz",
		}))

	// S2: Multi-segment split repeated arrays and submessages (5 segments each)
	// verifying linear concatenation without overwriting earlier segments.
	{
		encodeSub := func(fn func(e *Encoder)) []byte {
			e := NewEncoder(32)
			fn(e)
			return append([]byte(nil), e.Finish()...)
		}
		encodeSeg := func(subField []byte, tagStr string, pref uint32, nbID uint32, nbLabel string, withF1 bool) []byte {
			e := NewEncoder(64)
			if withF1 {
				e.WriteUint(1, 1)
			}
			e.WriteStringArr(9, []string{tagStr})
			e.WriteUint32Arr(10, []uint32{pref})
			nbBody := encodeSub(func(ne *Encoder) {
				ne.WriteUint(1, uint64(nbID))
				ne.WriteString(2, nbLabel)
			})
			arrBody := cat([]byte{WireSubMsg, 0x03}, AppendVarint(nil, uint64(len(nbBody))), nbBody)
			raw := append([]byte(nil), e.Finish()...)
			if subField != nil {
				raw = append(raw, appendTag(nil, 8, WireSubMsg)...)
				raw = AppendVarint(raw, uint64(len(subField)))
				raw = append(raw, subField...)
			}
			raw = append(raw, appendTag(nil, 11, WireArray)...)
			raw = AppendVarint(raw, uint64(len(arrBody)))
			raw = append(raw, arrBody...)
			return raw
		}
		seg1 := encodeSeg(encodeSub(func(e *Encoder) { e.WriteUint(1, 10) }), "s0", 100, 1, "n0", true)
		seg2 := encodeSeg(encodeSub(func(e *Encoder) { e.WriteString(2, "merged") }), "s1", 200, 2, "n1", false)
		seg3 := encodeSeg(encodeSub(func(e *Encoder) { e.WriteBool(3, true) }), "s2", 300, 3, "n2", false)
		seg4 := encodeSeg(encodeSub(func(e *Encoder) { e.WriteInt(4, -42) }), "s3", 400, 4, "n3", false)
		seg5 := encodeSeg(nil, "s4", 500, 5, "n4", false)
		combined := cat(seg1, seg2, seg3, seg4, seg5)
		var decoded TestAllTypes
		if err := Unmarshal(combined, &decoded); err != nil {
			t.Fatalf("Unmarshal(split segments): %v", err)
		}
		if len(decoded.F9StringArr) != 5 || len(decoded.F10Uint32Arr) != 5 || len(decoded.F11SubMsgArr) != 5 ||
			decoded.F8SubMsg == nil || decoded.F8SubMsg.ID != 10 || decoded.F8SubMsg.Label != "merged" ||
			!decoded.F8SubMsg.Flag || decoded.F8SubMsg.Score != -42 {
			t.Fatalf("split segment merge mismatch: %+v", decoded)
		}
		blindSplit, err := DecodeBlind(combined)
		if err != nil {
			t.Fatalf("DecodeBlind(split segments): %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "audit_s_split_repeated_array_segments",
			Category:      "S_SecurityAudit",
			Description:   "5 concatenated single-element WireArray segments across string, uint32, and submessage fields plus 4-segment submessage merge",
			Schema:        "TestAllTypes",
			WireHex:       hex.EncodeToString(combined),
			WireByteLen:   len(combined),
			PresentFields: inspectPresentFields(combined),
			ExpectedBlind: sanitizeBlindMapForGoldenJSON(blindSplit).(map[string]any),
		})
	}

	// S3: Duplicate 64-bit WireMap keys above 2^53-1 verifying last-write-wins
	// deduplication by numeric value (catches table-reference identity map keys).
	{
		k1 := uint64(9007199254740993) // 2^53 + 1
		k2 := uint64(math.MaxUint64)
		var mapBody []byte
		mapBody = append(mapBody, WireUint, WireString)
		mapBody = AppendVarint(mapBody, 3) // 3 entries, 2 share k1
		mapBody = AppendVarint(mapBody, k1)
		mapBody = AppendVarint(mapBody, 5)
		mapBody = append(mapBody, "first"...)
		mapBody = AppendVarint(mapBody, k2)
		mapBody = AppendVarint(mapBody, 3)
		mapBody = append(mapBody, "max"...)
		mapBody = AppendVarint(mapBody, k1)
		mapBody = AppendVarint(mapBody, 4)
		mapBody = append(mapBody, "last"...)
		pktDupU64 := cat(appendTag(nil, 1, WireMap), AppendVarint(nil, uint64(len(mapBody))), mapBody)
		blindDup, err := DecodeBlind(pktDupU64)
		if err != nil {
			t.Fatalf("DecodeBlind(dup u64 map keys): %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "audit_s_map_u64_duplicate_keys_above_53bit",
			Category:      "S_SecurityAudit",
			Description:   "WireMap<uint64, string> with duplicate keys above 2^53-1 verifying value-based last-write-wins deduplication",
			Schema:        "ManualU64DupMapKeys",
			WireHex:       hex.EncodeToString(pktDupU64),
			WireByteLen:   len(pktDupU64),
			PresentFields: inspectPresentFields(pktDupU64),
			ExpectedBlind: sanitizeBlindMapForGoldenJSON(blindDup).(map[string]any),
		})
	}

	// S4: Empty WireArray(WireMap) followed by non-empty WireArray(WireMap<string, uint>)
	// for the same field number (catches wildcard inner-map shapes checking placeholder key_wt=0
	// before wildcard handling).
	{
		emptyArrBody := []byte{WireMap, 0x01} // elem_wt=WireMap, count=0
		mapElemBody := cat(
			[]byte{WireString, WireUint},
			AppendVarint(nil, 1),
			AppendVarint(nil, 1), []byte("k"),
			AppendVarint(nil, 42),
		)
		nonEmptyArrBody := cat(
			[]byte{WireMap},
			AppendVarint(nil, 1),
			AppendVarint(nil, uint64(len(mapElemBody))),
			mapElemBody,
		)
		pktEmptyArrMap := cat(
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(emptyArrBody))), emptyArrBody,
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(nonEmptyArrBody))), nonEmptyArrBody,
		)
		blindEmptyArrMap, err := DecodeBlind(pktEmptyArrMap)
		if err != nil {
			t.Fatalf("DecodeBlind(empty array of map concat): %v", err)
		}
		out = append(out, ConformanceVector{
			Name:          "audit_s_empty_array_of_map_concat_string_keys",
			Category:      "S_SecurityAudit",
			Description:   "Empty WireArray(WireMap) concatenated with WireArray(WireMap<string, uint>) for the same field",
			Schema:        "ManualEmptyArrayOfMapConcat",
			WireHex:       hex.EncodeToString(pktEmptyArrMap),
			WireByteLen:   len(pktEmptyArrMap),
			PresentFields: inspectPresentFields(pktEmptyArrMap),
			ExpectedBlind: sanitizeBlindMapForGoldenJSON(blindEmptyArrMap).(map[string]any),
		})
	}

	return out
}

func buildSecurityAuditInvalidWireCases() []InvalidWireCase {
	var out []InvalidWireCase
	add := func(name, category, desc string, raw []byte) {
		out = append(out, InvalidWireCase{Name: name, Category: category, Description: desc, WireHex: hex.EncodeToString(raw)})
	}
	addBlindOnly := func(name, category, desc string, raw []byte) {
		out = append(out, InvalidWireCase{Name: name, Category: category, Description: desc, BlindOnly: true, WireHex: hex.EncodeToString(raw)})
	}
	cat := func(parts ...[]byte) []byte {
		var b []byte
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	varint9 := func(v uint64) []byte {
		var buf [9]byte
		buf[0] = 0x00
		for i := 0; i < 8; i++ {
			buf[1+i] = byte(v >> (8 * i))
		}
		return buf[:]
	}

	// 1-2. Signed 64-bit negative length (-10 = 0xFFFFFFFFFFFFFFF6) in a 10-byte packet
	// (resets pos + (-10) = 0 in signed-int64 languages if negative lengths are not rejected).
	neg10 := uint64(0xFFFFFFFFFFFFFFF6)
	add("invalid_signed_neg10_bytes_length_loop_guard", "LengthOutOfBounds",
		"10-byte packet with Field #7 WireBytes 9-byte length 0xFFFFFFFFFFFFFFF6 (-10 signed int64, guards against pos += len infinite loop)",
		cat(appendTag(nil, 7, WireBytes), varint9(neg10)))
	add("invalid_signed_neg10_submsg_length_loop_guard", "LengthOutOfBounds",
		"10-byte packet with Field #8 WireSubMsg 9-byte length 0xFFFFFFFFFFFFFFF6 (-10 signed int64, guards Opaque submsg scanners)",
		cat(appendTag(nil, 8, WireSubMsg), varint9(neg10)))

	// 3-4. Signed 64-bit negative count (-1 = MaxUint64) in WireArray and WireMap headers.
	neg1ArrBody := cat([]byte{WireUint}, varint9(math.MaxUint64))
	add("invalid_signed_neg1_array_count_wrap", "CorruptWireArray",
		"Field #10 WireArray(WireUint) with 9-byte count MaxUint64 (-1 signed int64)",
		cat(appendTag(nil, 10, WireArray), AppendVarint(nil, uint64(len(neg1ArrBody))), neg1ArrBody))
	neg1MapBody := cat([]byte{WireString, WireUint}, varint9(math.MaxUint64))
	add("invalid_signed_neg1_map_count_wrap", "CorruptWireMap",
		"Field #12 WireMap(WireString, WireUint) with 9-byte count MaxUint64 (-1 signed int64)",
		cat(appendTag(nil, 12, WireMap), AppendVarint(nil, uint64(len(neg1MapBody))), neg1MapBody))

	// 5-6. Canonical ascending fast-path 7-byte OOM amplification bombs (count=4_000_000, 0 elem bytes).
	arrStrBombBody := cat([]byte{WireString}, AppendVarint(nil, 4_000_000))
	add("invalid_canonical_array_oom_amplification_7b", "CorruptWireArray",
		"Canonical ascending TestAllTypes with F1Uint32=1 and 7-byte F9StringArr claiming count=4,000,000 with 0 element bytes",
		cat(AppendVarint(appendTag(nil, 1, WireUint), 1),
			appendTag(nil, 9, WireArray), AppendVarint(nil, uint64(len(arrStrBombBody))), arrStrBombBody))
	arrSubBombBody := cat([]byte{WireSubMsg}, AppendVarint(nil, 4_000_000))
	add("invalid_canonical_submsg_array_oom_amplification", "CorruptWireArray",
		"Canonical ascending TestAllTypes with F11SubMsgArr claiming count=4,000,000 with 0 element bytes",
		cat(AppendVarint(appendTag(nil, 1, WireUint), 1),
			appendTag(nil, 11, WireArray), AppendVarint(nil, uint64(len(arrSubBombBody))), arrSubBombBody))

	// 7-9. Invalid UTF-8 inside unknown containers and mismatched-wire-type known fields.
	unkStrArrBody := []byte{WireString, 0x03, 0x05, 0xFF, 0xFE}
	add("invalid_unknown_wire_string_array_bad_utf8", "InvalidUTF8",
		"Unknown field #99 WireArray(WireString) containing invalid UTF-8 [0xFF, 0xFE]",
		cat(appendTag(nil, 99, WireArray), AppendVarint(nil, uint64(len(unkStrArrBody))), unkStrArrBody))
	unkSubBody := cat(appendTag(nil, 1, WireString), AppendVarint(nil, 3), []byte{0xED, 0xA0, 0x80})
	add("invalid_unknown_wire_submsg_bad_utf8", "InvalidUTF8",
		"Unknown field #99 WireSubMsg containing inner WireString with UTF-16 surrogate [0xED, 0xA0, 0x80]",
		cat(appendTag(nil, 99, WireSubMsg), AppendVarint(nil, uint64(len(unkSubBody))), unkSubBody))
	add("invalid_mismatched_known_field_wire_string_bad_utf8", "InvalidUTF8",
		"Known field #1 (F1Uint32) encoded with mismatched WireString containing invalid UTF-8 [0xFF]",
		cat(appendTag(nil, 1, WireString), AppendVarint(nil, 1), []byte{0xFF}))

	// 10. Inner Field #0 whose length prefix overflows its enclosing WireSubMsg into outer bytes.
	// Enclosing F8SubMsg claims 4 bytes: [0x19 (Field #0 WireSubMsg), 0x15 (len=10), 0x21, 0x01],
	// followed by valid outer bytes (10 bytes total so reading outer buffer would not hit EOF).
	innerF0Overflow := []byte{0x19, 0x15, 0x21, 0x01}
	outerValidTail := cat(
		AppendVarint(appendTag(nil, 1, WireUint), 42),
		AppendVarint(appendTag(nil, 2, WireUint), 99),
		appendTag(nil, 6, WireString), AppendVarint(nil, 6), []byte("abcdef"),
	)
	add("invalid_inner_field0_overflows_submsg_boundary", "CorruptField0",
		"F8SubMsg (4B) containing inner Field #0 claiming 10 bytes extending past submessage end into outer packet bytes",
		cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(innerF0Overflow))), innerF0Overflow, outerValidTail))

	// 11. Field #0 SchemaMeta with Field #3 (children) map using wrong value wire type WireUint instead of WireSubMsg.
	badF0ChildrenBody := cat(
		appendTag(nil, 3, WireMap),
		AppendVarint(nil, 5),
		[]byte{WireUint, WireUint, 0x03, 0x11, 0x03}, // key=8, val=1 (wrong val type)
	)
	add("invalid_field0_children_map_wrong_value_type", "CorruptField0",
		"Field #0 SchemaMeta Field #3 (children) WireMap with wrong value type WireUint instead of WireSubMsg",
		cat(appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(badF0ChildrenBody))), badF0ChildrenBody,
			AppendVarint(appendTag(nil, 1, WireUint), 1)))

	// 12. 32 nested WireSubMsgs containing a scalar WireArray(WireUint) at depth 33.
	scalarArrAt33 := cat(appendTag(nil, 10, WireArray), AppendVarint(nil, 3), []byte{WireUint, 0x03, 0x03})
	depth32WithArr := scalarArrAt33
	for range 32 {
		depth32WithArr = cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(depth32WithArr))), depth32WithArr)
	}
	add("invalid_depth_32_submsg_with_scalar_array", "MaliciousDepthBomb",
		"32 nested WireSubMsg containers wrapping a scalar WireArray(WireUint) at depth 33 (exceeds MaxNestingDepth=32)",
		depth32WithArr)

	// 13. 16 nested WireArray(WireSubMsg) wrapping an inner WireSubMsg (16*2 + 1 = depth 33 > 32).
	// Catches typed decoders that count WireArray(WireSubMsg) as +1 depth instead of +2.
	arrSubDepth33 := cat(appendTag(nil, 8, WireSubMsg), AppendVarint(nil, 0)) // inner submsg at depth 33
	for range 16 {
		elem := cat(AppendVarint(nil, uint64(len(arrSubDepth33))), arrSubDepth33)
		arrBody := cat([]byte{WireSubMsg}, AppendVarint(nil, 1), elem)
		arrSubDepth33 = cat(appendTag(nil, 11, WireArray), AppendVarint(nil, uint64(len(arrBody))), arrBody)
	}
	add("invalid_nested_array_of_submsg_depth_33", "MaliciousDepthBomb",
		"16 nested WireArray(WireSubMsg) containers wrapping a WireSubMsg at depth 33 (each WireArray+WireSubMsg adds 2 depth)",
		arrSubDepth33)

	// 14. Empty WireArray(WireMap) followed by concrete WireMap<string, uint> then conflicting WireMap<uint, uint>.
	emptyArrMapBody := []byte{WireMap, 0x01}
	strMapElem := cat([]byte{WireString, WireUint}, AppendVarint(nil, 1), AppendVarint(nil, 1), []byte("k"), AppendVarint(nil, 1))
	strArrMapBody := cat([]byte{WireMap}, AppendVarint(nil, 1), AppendVarint(nil, uint64(len(strMapElem))), strMapElem)
	uintMapElem := cat([]byte{WireUint, WireUint}, AppendVarint(nil, 1), AppendVarint(nil, 1), AppendVarint(nil, 2))
	uintArrMapBody := cat([]byte{WireMap}, AppendVarint(nil, 1), AppendVarint(nil, uint64(len(uintMapElem))), uintMapElem)
	addBlindOnly("invalid_empty_array_of_map_then_mismatched_key_wt", "ShapeMismatch",
		"Empty WireArray(WireMap) bound to WireMap<string, uint> then followed by WireMap<uint, uint> on same field",
		cat(
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(emptyArrMapBody))), emptyArrMapBody,
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(strArrMapBody))), strArrMapBody,
			appendTag(nil, 1, WireArray), AppendVarint(nil, uint64(len(uintArrMapBody))), uintArrMapBody,
		))

	// 15. Cross-block Field #0 recursive collision inside nested submsgs[8] (block 1 maps 1->"dup", block 2 maps 2->"dup", both present).
	subMeta1 := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, 8), []byte{WireUint, WireString}, AppendVarint(nil, 1), AppendVarint(nil, 1), AppendVarint(nil, 3), []byte("dup"))
	f0Block1 := cat(appendTag(nil, 3, WireMap), AppendVarint(nil, uint64(4+len(subMeta1)+1)), []byte{WireUint, WireSubMsg}, AppendVarint(nil, 1), AppendVarint(nil, 8), AppendVarint(nil, uint64(len(subMeta1))), subMeta1)
	subMeta2 := cat(appendTag(nil, 2, WireMap), AppendVarint(nil, 8), []byte{WireUint, WireString}, AppendVarint(nil, 1), AppendVarint(nil, 2), AppendVarint(nil, 3), []byte("dup"))
	f0Block2 := cat(appendTag(nil, 3, WireMap), AppendVarint(nil, uint64(4+len(subMeta2)+1)), []byte{WireUint, WireSubMsg}, AppendVarint(nil, 1), AppendVarint(nil, 8), AppendVarint(nil, uint64(len(subMeta2))), subMeta2)
	subBodyBoth := cat(AppendVarint(appendTag(nil, 1, WireUint), 1), AppendVarint(appendTag(nil, 2, WireUint), 2))
	addBlindOnly("invalid_cross_block_field0_nested_submsg_collision", "CorruptField0",
		"Two Field #0 blocks whose merged submsgs[8] map fields #1 and #2 to \"dup\" while both are present in submessage #8",
		cat(
			appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Block1))), f0Block1,
			appendTag(nil, 0, WireSubMsg), AppendVarint(nil, uint64(len(f0Block2))), f0Block2,
			appendTag(nil, 8, WireSubMsg), AppendVarint(nil, uint64(len(subBodyBoth))), subBodyBoth,
		))

	return out
}

// Spec: §10 (#sec-10) -- validity and rejection rules across DecodeBlind and schema-aware decoders.
func TestMalformedWireRejectionConformance(t *testing.T) {
	cases := append(buildInvalidWireCases(), buildEdgeInvalidWireCases()...)
	cases = append(cases, buildReviewInvalidWireCases()...)
	cases = append(cases, buildAuditInvalidWireCases()...)
	cases = append(cases, buildEditionsInvalidWireCases()...)
	cases = append(cases, buildEdgeHardeningInvalidWireCases()...)
	cases = append(cases, buildRound2InvalidWireCases()...)
	cases = append(cases, buildSecurityAuditInvalidWireCases()...)
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			raw, err := hex.DecodeString(tc.WireHex)
			if err != nil {
				t.Fatalf("bad hex in test case %s: %v", tc.Name, err)
			}

			// 1. DecodeBlind must return an error and never panic on EVERY malformed/malicious case
			if _, err := DecodeBlind(raw); err == nil {
				t.Errorf("[%s] expected DecodeBlind to return error on malformed/malicious input %x", tc.Name, raw)
			}

			// 2. For all !BlindOnly cases, schema-aware decoders and Opaque splicing MUST also reject
			if !tc.BlindOnly {
				switch tc.Schema {
				case "TestEditions2023":
					var m pb.TestEditions2023
					if err := m.UnmarshalOmniBuf(raw, false); err == nil {
						t.Errorf("[%s] expected pb.TestEditions2023.UnmarshalOmniBuf to return error on %x", tc.Name, raw)
					}
					if err := Unmarshal(raw, &m); err == nil {
						t.Errorf("[%s] expected Unmarshal(TestEditions2023) to return error on %x", tc.Name, raw)
					}
				case "TestEditions2024":
					var m pb.TestEditions2024
					if err := m.UnmarshalOmniBuf(raw, false); err == nil {
						t.Errorf("[%s] expected pb.TestEditions2024.UnmarshalOmniBuf to return error on %x", tc.Name, raw)
					}
					if err := Unmarshal(raw, &m); err == nil {
						t.Errorf("[%s] expected Unmarshal(TestEditions2024) to return error on %x", tc.Name, raw)
					}
				case "TestEditions2026":
					var m pb.TestEditions2026
					if err := m.UnmarshalOmniBuf(raw, false); err == nil {
						t.Errorf("[%s] expected pb.TestEditions2026.UnmarshalOmniBuf to return error on %x", tc.Name, raw)
					}
					if err := Unmarshal(raw, &m); err == nil {
						t.Errorf("[%s] expected Unmarshal(TestEditions2026) to return error on %x", tc.Name, raw)
					}
				default:
					var allTypes TestAllTypes
					if err := Unmarshal(raw, &allTypes); err == nil {
						t.Errorf("[%s] expected Unmarshal(TestAllTypes) to return error on %x", tc.Name, raw)
					}
					var allTypesZC TestAllTypes
					if err := UnmarshalZeroCopy(raw, &allTypesZC); err == nil {
						t.Errorf("[%s] expected UnmarshalZeroCopy(TestAllTypes) to return error on %x", tc.Name, raw)
					}
					var pbAll pb.TestAllTypes
					if err := pbAll.UnmarshalOmniBuf(raw, false); err == nil {
						t.Errorf("[%s] expected pb.TestAllTypes.UnmarshalOmniBuf to return error on %x", tc.Name, raw)
					}
				}
			}
			if (tc.Schema == "" || tc.Schema == "TestAllTypes") && (!tc.BlindOnly || tc.Category == "InvalidUTF8") {
				var opAll pb.OpaqueTestAllTypes
				_ = opAll.Unmarshal(raw)
				opAll.SetF1Uint32(1)
				if _, err := opAll.TryMarshalAppend(nil); err == nil {
					t.Errorf("[%s] expected pb.OpaqueTestAllTypes.TryMarshalAppend to return error on %x", tc.Name, raw)
				}
			}

			// 3. All Table-Driven, Plugin-Generated, Opaque, and O(1) readers must never panic
			exerciseAllReadersNoPanic(raw)
		})
	}
}

// ============================================================================
// 5. Go Native Fuzz Target (Seeded with Golden Conformance Corpus)
// ============================================================================

func FuzzConformanceNoPanic(f *testing.F) {
	// Seed with compact valid packets (keeping byte length small so Go's O(N^2)
	// coverage minimizer in internal/fuzz/minimize.go completes in milliseconds)
	compact := PeerUpdate{
		ASN:       64512,
		RouterID:  "rtr",
		Active:    true,
		UptimeSec: 60,
		RssiDbm:   -50,
		CPULoad:   0.5,
		Tags:      []string{"t"},
		Prefixes:  []uint32{1},
		Location:  Location{Region: "eu", Datacenter: "dc", City: "fra", Rack: 1, Latitude: 50.1, Longitude: 8.6},
		Neighbors: []Neighbor{{PeerASN: 1, Router: "n", LatencyUS: 10, Established: true}},
		Sequence:  1,
	}
	enc := NewEncoder(128)
	f.Add(append([]byte(nil), EncodePeerOmniBuf(enc, &compact, false)...))
	enc.Reset()
	enc.WriteField0Fields(map[uint32]string{1: "asn", 2: "rtr"})
	enc.WriteUint(1, 64512)
	enc.WriteString(2, "rtr")
	f.Add(append([]byte(nil), enc.Finish()...))

	// Seed with all invalid / malicious wire cases
	for _, ic := range buildInvalidWireCases() {
		if b, err := hex.DecodeString(ic.WireHex); err == nil {
			f.Add(b)
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 512 {
			return
		}
		// None of the decoders, plugin methods, Opaque getters, or O(1) readers may ever panic on arbitrary byte streams
		_, _ = DecodeBlind(data)
		exerciseAllReadersNoPanic(data)
	})
}

// Spec: §3.3 (#sec-3-3), §6.4 (#sec-6-4), §6.5 (#sec-6-5) -- single-pass backpatching widening from 2-byte to 4-byte length prefix past 16,383 bytes.
func TestLargeContainerExpansionOver16KB(t *testing.T) {
	// Construct a PeerUpdate where nested Location (> 20 KB), packed Prefixes (> 20 KB),
	// and repeated Neighbors (multiple > 18 KB elements, total array > 40 KB) all exceed
	// the 2-byte Prefix-Varint limit (16,383 bytes) and trigger automatic 4-byte expansion.
	bigCity := strings.Repeat("Frankfurt-DE-", 1600)  // 20,800 bytes
	bigRouter := strings.Repeat("rtr-core-01.", 1600) // 19,200 bytes
	bigPrefixes := make([]uint32, 6000)
	for i := range bigPrefixes {
		bigPrefixes[i] = uint32(100000 + i) // 4B varint each -> 24,000+ bytes
	}

	orig := SamplePeerUpdate()
	orig.Location.City = bigCity
	orig.Prefixes = bigPrefixes
	orig.Neighbors[0].Router = bigRouter
	orig.Neighbors[2].Router = bigRouter

	// 1. Encoder API
	enc := NewEncoder(1024)
	pktEnc := append([]byte(nil), EncodePeerOmniBuf(enc, &orig, false)...)

	// 2. Direct Encoder
	pktDirect := EncodePeerOmniBufDirect(nil, &orig)
	if !reflect.DeepEqual(pktEnc, pktDirect) {
		t.Fatalf("large container EncodePeerOmniBuf vs Direct mismatch: len %d vs %d", len(pktEnc), len(pktDirect))
	}

	// 3. Table-Driven Marshal on *PeerUpdate and *pb.PeerUpdate
	pktTable, err := Marshal(&orig)
	if err != nil {
		t.Fatalf("table Marshal large PeerUpdate failed: %v", err)
	}
	if !reflect.DeepEqual(pktTable, pktDirect) {
		t.Fatalf("table Marshal large PeerUpdate bytes mismatch")
	}

	// 4. Plugin-Generated MarshalOmniBufAppend on *pb.PeerUpdate (omits proto3 false bool on Neighbors[3])
	pbIn := SamplePBPeerUpdate(&orig)
	pktPlugin := pbIn.MarshalOmniBufAppend(nil)
	if len(pktPlugin) != len(pktDirect)-1 {
		t.Fatalf("plugin MarshalOmniBufAppend large PeerUpdate len = %d, want %d", len(pktPlugin), len(pktDirect)-1)
	}
	var outPluginDirect PeerUpdate
	if err := DecodePeerOmniBufInto(pktPlugin, &outPluginDirect, false); err != nil {
		t.Fatalf("DecodePeerOmniBufInto(pktPlugin) failed: %v", err)
	}
	if !reflect.DeepEqual(outPluginDirect, orig) {
		t.Fatalf("DecodePeerOmniBufInto(pktPlugin) large packet mismatch")
	}

	// Verify round-trip decoding across all decoders + O(1) header-hopping
	var outDirect PeerUpdate
	if err := DecodePeerOmniBufInto(pktDirect, &outDirect, false); err != nil {
		t.Fatalf("DecodePeerOmniBufInto large packet failed: %v", err)
	}
	if !reflect.DeepEqual(outDirect, orig) {
		t.Fatalf("DecodePeerOmniBufInto large packet mismatch")
	}

	var outTable PeerUpdate
	if err := Unmarshal(pktDirect, &outTable); err != nil {
		t.Fatalf("table Unmarshal large packet failed: %v", err)
	}
	if !reflect.DeepEqual(outTable, orig) {
		t.Fatalf("table Unmarshal large packet mismatch")
	}

	var outPlugin pb.PeerUpdate
	if err := outPlugin.UnmarshalOmniBuf(pktDirect, false); err != nil {
		t.Fatalf("plugin UnmarshalOmniBuf large packet failed: %v", err)
	}
	if outPlugin.Location.City != bigCity || outPlugin.Neighbors[2].Router != bigRouter || len(outPlugin.Prefixes) != len(bigPrefixes) || outPlugin.Sequence != orig.Sequence {
		t.Fatalf("plugin UnmarshalOmniBuf large packet field mismatch")
	}

	// Verify O(1) header-hop across >16KB containers reaches Field #11 (Sequence) and nested fields
	if gotSeq, ok := ReadUint(pktDirect, FieldPeerSequence); !ok || gotSeq != orig.Sequence {
		t.Fatalf("ReadUint(Sequence) after >16KB containers = %d, %v", gotSeq, ok)
	}
	if gotCity, ok := ReadNestedString(pktDirect, FieldPeerLocation, FieldLocCity); !ok || gotCity != bigCity {
		t.Fatalf("ReadNestedString(Location.City > 20KB) failed: ok=%v, len=%d", ok, len(gotCity))
	}
	if gotRtr, ok := ReadArrNestedString(pktDirect, FieldPeerNeighbors, 2, FieldNeighRouter); !ok || gotRtr != bigRouter {
		t.Fatalf("ReadArrNestedString(Neighbors[2].Router > 19KB) failed: ok=%v, len=%d", ok, len(gotRtr))
	}

	// Verify DecodeBlind on large containers
	blind, err := DecodeBlind(pktDirect)
	if err != nil {
		t.Fatalf("DecodeBlind large packet failed: %v", err)
	}
	if blind["field_11"] != orig.Sequence {
		t.Fatalf("DecodeBlind large packet field_11 = %v, want %d", blind["field_11"], orig.Sequence)
	}
}

// Spec: §11.2 (#sec-11-2), §11.3 (#sec-11-3) -- cross-language conformance runner IPC protocol and all 4 tiers.
func TestConformanceRunnerAdapterHarness(t *testing.T) {
	tmpDir := t.TempDir()
	runnerBin := filepath.Join(tmpDir, "conformance-runner")
	adapterBin := filepath.Join(tmpDir, "conformance-go")

	if out, err := func() *exec.Cmd {
		c := exec.Command("go", "build", "-o", runnerBin, "./cmd/conformance-runner")
		c.Dir = ".."
		return c
	}().CombinedOutput(); err != nil {
		t.Fatalf("build conformance-runner failed: %v\n%s", err, out)
	}
	if out, err := exec.Command("go", "build", "-o", adapterBin, "./cmd/conformance-go").CombinedOutput(); err != nil {
		t.Fatalf("build conformance-go failed: %v\n%s", err, out)
	}

	// 1. Run via conformance.RunSuite with empty corpusPath (uses self-contained embedded corpus)
	sum, err := conformance.RunSuite(adapterBin, "")
	if err != nil {
		t.Fatalf("conformance.RunSuite failed: %v", err)
	}
	if len(sum.Failures) > 0 {
		t.Fatalf("conformance failures (%d):\n%s", len(sum.Failures), strings.Join(sum.Failures, "\n"))
	}
	if sum.PassedCases == 0 {
		t.Fatalf("expected >0 passed conformance cases")
	}

	// 2. Verify standalone conformance-runner CLI runs self-contained from tmpDir (without testdata/ on disk)
	// #nosec G204 -- runnerBin and adapterBin are built in t.TempDir() above
	cmdRunner := exec.Command(runnerBin, adapterBin)
	cmdRunner.Dir = tmpDir
	out, err := cmdRunner.CombinedOutput()
	if err != nil {
		t.Fatalf("self-contained conformance-runner CLI failed: %v\n%s", err, out)
	}
	t.Logf("\n%s", strings.TrimSpace(string(out)))

	// 3. Verify --tier filtering restricts execution to the requested tiers
	if _, err := conformance.ParseTierFilter("invalid_tier"); err == nil {
		t.Fatalf("expected ParseTierFilter to reject unknown tier")
	}
	blindFilter, err := conformance.ParseTierFilter("blind")
	if err != nil {
		t.Fatalf("ParseTierFilter(blind) failed: %v", err)
	}
	blindSum, err := conformance.RunSuiteWithOptions(conformance.RunOptions{
		AdapterBinary: adapterBin,
		EnabledTiers:  blindFilter,
	})
	if err != nil {
		t.Fatalf("RunSuiteWithOptions(blind) failed: %v", err)
	}
	if blindSum.ByTier[conformance.TestTierBlind] == 0 || blindSum.TotalCases != blindSum.ByTier[conformance.TestTierBlind] {
		t.Fatalf("expected only TIER_BLIND cases to run, got ByTier=%v Total=%d", blindSum.ByTier, blindSum.TotalCases)
	}

	// #nosec G204 -- runnerBin and adapterBin are built in t.TempDir() above
	cmdTier := exec.Command(runnerBin, "--tier=blind,struct", "--json", adapterBin)
	cmdTier.Dir = tmpDir
	tierOut, err := cmdTier.CombinedOutput()
	if err != nil {
		t.Fatalf("conformance-runner --tier=blind,struct failed: %v\n%s", err, tierOut)
	}
	var parsedTierSum conformance.Summary
	if err := json.Unmarshal(tierOut, &parsedTierSum); err != nil {
		t.Fatalf("unmarshal --json output failed: %v\n%s", err, tierOut)
	}
	if parsedTierSum.ByTier[conformance.TestTierPlugin] != 0 || parsedTierSum.ByTier[conformance.TestTierProtobufTypes] != 0 {
		t.Fatalf("expected plugin and proto tiers to be 0 when --tier=blind,struct, got %v", parsedTierSum.ByTier)
	}
	if parsedTierSum.ByTier[conformance.TestTierBlind] == 0 || parsedTierSum.ByTier[conformance.TestTierAnnotatedStruct] == 0 {
		t.Fatalf("expected blind and struct tiers > 0 when --tier=blind,struct, got %v", parsedTierSum.ByTier)
	}
}
