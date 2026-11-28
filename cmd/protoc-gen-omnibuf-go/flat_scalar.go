package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/omnibuf/omnibuf-go/wire"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func sortedMessageFields(msg *protogen.Message) []*protogen.Field {
	ordered := slices.Clone(msg.Fields)
	slices.SortFunc(ordered, func(a, b *protogen.Field) int {
		return cmp.Compare(a.Desc.Number(), b.Desc.Number())
	})
	return ordered
}

func isSamePkgFlatScalar(parent, child *protogen.Message) bool {
	if parent == nil || child == nil || parent.GoIdent.GoImportPath != child.GoIdent.GoImportPath {
		return false
	}
	return isFlatScalarMessage(sortedMessageFields(child))
}

func isFlatScalarMessage(orderedFields []*protogen.Field) bool {
	if len(orderedFields) == 0 || len(orderedFields) > 32 {
		return false
	}
	for _, f := range orderedFields {
		if f.Desc.IsMap() || f.Desc.IsList() {
			return false
		}
		if f.Desc.Number() < 1 || f.Desc.Number() > 1023 {
			return false
		}
		switch f.Desc.Kind() {
		case protoreflect.BoolKind,
			protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Int32Kind, protoreflect.Sint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind,
			protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind,
			protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind,
			protoreflect.FloatKind, protoreflect.DoubleKind,
			protoreflect.StringKind, protoreflect.BytesKind:
		default:
			return false
		}
	}
	return true
}

func flatTagBytes(fnum uint16, wt uint8) []byte {
	rawTag := (uint64(fnum) << 4) | uint64(wt)
	if rawTag <= 127 {
		return []byte{byte(rawTag<<1) | 1}
	}
	u := uint16(rawTag<<2) | 2
	return []byte{byte(u), byte(u >> 8)}
}

// emitFlatScalarMarshal emits a single-allocation, direct-indexed MarshalOmniBufAppend
// for flat scalar messages with proto3 implicit presence (omitting zero values while
// preserving IEEE-754 -0.0). When dst already has spare capacity for the upper-bound
// wire size it skips varint sizing completely; otherwise it computes the exact size
// so fresh allocations never over-allocate.
func emitFlatScalarMarshal(g *protogen.GeneratedFile, typeName string, orderedFields []*protogen.Field) {
	g.P("// MarshalOmniBufAppend encodes ", typeName, " in a single forward pass using generated field tags.")
	g.P("func (x *", typeName, ") MarshalOmniBufAppend(dst []byte) []byte {")

	maxConst := 0
	var maxTerms []string
	for _, f := range orderedFields {
		fnum := uint16(f.Desc.Number())
		var tb []byte
		if f.Desc.Kind() == protoreflect.BoolKind {
			tb = flatTagBytes(fnum, wire.WireBoolTrue)
		} else {
			tb = flatTagBytes(fnum, wireTypeForField(f))
		}
		maxConst += len(tb)

		switch f.Desc.Kind() {
		case protoreflect.BoolKind:
			// Tag byte alone encodes true; false is omitted.
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Int32Kind, protoreflect.Sint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind:
			maxConst += 9
		case protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind, protoreflect.FloatKind:
			maxConst += 4
		case protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind, protoreflect.DoubleKind:
			maxConst += 8
		case protoreflect.StringKind, protoreflect.BytesKind:
			maxConst += 9
			maxTerms = append(maxTerms, fmt.Sprintf("len(x.%s)", f.GoName))
		}
	}

	maxNeedExpr := fmt.Sprintf("%d", maxConst)
	if len(maxTerms) > 0 {
		maxNeedExpr += " + " + strings.Join(maxTerms, " + ")
	}

	g.P("	pos := len(dst)")
	g.P("	if maxNeed := ", maxNeedExpr, "; cap(dst)-pos >= maxNeed {")
	g.P("		dst = dst[:pos+maxNeed]")
	g.P("	} else {")
	g.P("		need := 0")
	for _, f := range orderedFields {
		fnum := uint16(f.Desc.Number())
		var tb []byte
		if f.Desc.Kind() == protoreflect.BoolKind {
			tb = flatTagBytes(fnum, wire.WireBoolTrue)
		} else {
			tb = flatTagBytes(fnum, wireTypeForField(f))
		}
		tl := len(tb)
		switch f.Desc.Kind() {
		case protoreflect.BoolKind:
			g.P("		if x.", f.GoName, " {")
			g.P("			need += ", tl)
			g.P("		}")
		case protoreflect.Uint32Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl, " + wire.VarintSize(uint64(x.", f.GoName, "))")
			g.P("		}")
		case protoreflect.Uint64Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl, " + wire.VarintSize(x.", f.GoName, ")")
			g.P("		}")
		case protoreflect.Int32Kind, protoreflect.Sint32Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl, " + wire.VarintSize(wire.EncodeZigZag(int64(x.", f.GoName, ")))")
			g.P("		}")
		case protoreflect.Int64Kind, protoreflect.Sint64Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl, " + wire.VarintSize(wire.EncodeZigZag(x.", f.GoName, "))")
			g.P("		}")
		case protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl+4)
			g.P("		}")
		case protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind:
			g.P("		if x.", f.GoName, " != 0 {")
			g.P("			need += ", tl+8)
			g.P("		}")
		case protoreflect.FloatKind:
			g.P("		if math.Float32bits(x.", f.GoName, ") != 0 {")
			g.P("			need += ", tl+4)
			g.P("		}")
		case protoreflect.DoubleKind:
			g.P("		if math.Float64bits(x.", f.GoName, ") != 0 {")
			g.P("			need += ", tl+8)
			g.P("		}")
		case protoreflect.StringKind, protoreflect.BytesKind:
			g.P("		if l := len(x.", f.GoName, "); l > 0 {")
			g.P("			need += ", tl, " + wire.VarintSize(uint64(l)) + l")
			g.P("		}")
		}
	}
	g.P("		if need == 0 {")
	g.P("			return dst")
	g.P("		}")
	g.P("		if cap(dst)-pos >= need {")
	g.P("			dst = dst[:pos+need]")
	g.P("		} else if pos == 0 {")
	g.P("			dst = make([]byte, need)")
	g.P("		} else {")
	g.P("			next := make([]byte, pos+need, max(pos+need, cap(dst)*2))")
	g.P("			copy(next, dst)")
	g.P("			dst = next")
	g.P("		}")
	g.P("	}")

	emitTagWrites := func(tb []byte) {
		for ti, bByte := range tb {
			if ti == 0 {
				g.P(fmt.Sprintf("		dst[pos] = 0x%02x", bByte))
			} else {
				g.P(fmt.Sprintf("		dst[pos+%d] = 0x%02x", ti, bByte))
			}
		}
	}

	for i, f := range orderedFields {
		fnum := uint16(f.Desc.Number())
		if f.Desc.Kind() == protoreflect.BoolKind {
			tb := flatTagBytes(fnum, wire.WireBoolTrue)
			g.P("	if x.", f.GoName, " {")
			emitTagWrites(tb)
			g.P("		pos += ", len(tb))
			g.P("	}")
			continue
		}

		tb := flatTagBytes(fnum, wireTypeForField(f))
		switch f.Desc.Kind() {
		case protoreflect.Uint32Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", uint64(x.", f.GoName, "))")
			g.P("	}")
		case protoreflect.Uint64Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", x.", f.GoName, ")")
			g.P("	}")
		case protoreflect.Int32Kind, protoreflect.Sint32Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", wire.EncodeZigZag(int64(x.", f.GoName, ")))")
			g.P("	}")
		case protoreflect.Int64Kind, protoreflect.Sint64Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", wire.EncodeZigZag(x.", f.GoName, "))")
			g.P("	}")
		case protoreflect.Fixed32Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint32(dst[pos+", len(tb), ":], x.", f.GoName, ")")
			g.P("		pos += ", len(tb)+4)
			g.P("	}")
		case protoreflect.Sfixed32Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint32(dst[pos+", len(tb), ":], uint32(x.", f.GoName, "))")
			g.P("		pos += ", len(tb)+4)
			g.P("	}")
		case protoreflect.FloatKind:
			g.P("	if b_", i, " := math.Float32bits(x.", f.GoName, "); b_", i, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint32(dst[pos+", len(tb), ":], b_", i, ")")
			g.P("		pos += ", len(tb)+4)
			g.P("	}")
		case protoreflect.Fixed64Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint64(dst[pos+", len(tb), ":], x.", f.GoName, ")")
			g.P("		pos += ", len(tb)+8)
			g.P("	}")
		case protoreflect.Sfixed64Kind:
			g.P("	if x.", f.GoName, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint64(dst[pos+", len(tb), ":], uint64(x.", f.GoName, "))")
			g.P("		pos += ", len(tb)+8)
			g.P("	}")
		case protoreflect.DoubleKind:
			g.P("	if b_", i, " := math.Float64bits(x.", f.GoName, "); b_", i, " != 0 {")
			emitTagWrites(tb)
			g.P("		binary.LittleEndian.PutUint64(dst[pos+", len(tb), ":], b_", i, ")")
			g.P("		pos += ", len(tb)+8)
			g.P("	}")
		case protoreflect.StringKind:
			g.P("	if l := len(x.", f.GoName, "); l > 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", uint64(l))")
			g.P("		pos = wire.CopyStringAt(dst, pos, x.", f.GoName, ")")
			g.P("	}")
		case protoreflect.BytesKind:
			g.P("	if l := len(x.", f.GoName, "); l > 0 {")
			emitTagWrites(tb)
			g.P("		pos = wire.PutVarintAt(dst, pos+", len(tb), ", uint64(l))")
			g.P("		pos = wire.CopyBytesAt(dst, pos, x.", f.GoName, ")")
			g.P("	}")
		}
	}

	g.P("	return dst[:pos]")
	g.P("}")
	g.P()
}

// emitFlatScalarUnmarshal emits unmarshalFlatFast (an in-order optional-field fast path
// callable directly by parent messages and UnmarshalOmniBuf) plus the UnmarshalOmniBuf
// wrapper. Handles both fully-populated and arbitrarily sparse canonical-order packets;
// out-of-order, duplicated, unknown, Field #0, non-ASCII, or corrupt packets return
// false without mutating x and fall back cleanly to decodeOmniBuf.
func emitFlatScalarUnmarshal(g *protogen.GeneratedFile, typeName string, orderedFields []*protogen.Field) {
	g.P("// UnmarshalOmniBuf decodes data into ", typeName, " using generated fast path with switch fallback.")
	g.P("func (x *", typeName, ") UnmarshalOmniBuf(data []byte, zeroCopy bool) error {")
	g.P("	if x == nil {")
	g.P(`		return fmt.Errorf("omnibuf: Unmarshal requires non-nil pointer")`)
	g.P("	}")
	g.P("	if x.unmarshalFlatFast(data, zeroCopy) {")
	g.P("		return nil")
	g.P("	}")
	g.P("	return x.decodeOmniBuf(data, zeroCopy, 0, false)")
	g.P("}")
	g.P()

	g.P("func (x *", typeName, ") unmarshalFlatFast(data []byte, zeroCopy bool) bool {")
	g.P("	if len(data) == 0 {")
	g.P("		_omnibufProtoState_", typeName, ".Reset(unsafe.Pointer(x), false)")
	for _, f := range orderedFields {
		switch f.Desc.Kind() {
		case protoreflect.BoolKind:
			g.P("		x.", f.GoName, " = false")
		case protoreflect.StringKind:
			g.P(`		x.`, f.GoName, ` = ""`)
		case protoreflect.BytesKind:
			g.P("		x.", f.GoName, " = nil")
		default:
			g.P("		x.", f.GoName, " = 0")
		}
	}
	g.P("		return true")
	g.P("	}")

	type strFieldInfo struct {
		idx   int
		field *protogen.Field
	}
	var strFields []strFieldInfo
	var bytesFields []strFieldInfo
	var assignStmts []string

	// Declare zero-initialized locals for every field so omitted fields reset cleanly on commit.
	for i, f := range orderedFields {
		switch f.Desc.Kind() {
		case protoreflect.BoolKind:
			g.P("	var f_", i, " bool")
		case protoreflect.Uint32Kind:
			g.P("	var f_", i, " uint32")
		case protoreflect.Uint64Kind:
			g.P("	var f_", i, " uint64")
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			g.P("	var f_", i, " int32")
		case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
			g.P("	var f_", i, " int64")
		case protoreflect.Fixed32Kind:
			g.P("	var f_", i, " uint32")
		case protoreflect.Fixed64Kind:
			g.P("	var f_", i, " uint64")
		case protoreflect.FloatKind:
			g.P("	var f_", i, " float32")
		case protoreflect.DoubleKind:
			g.P("	var f_", i, " float64")
		case protoreflect.StringKind:
			g.P("	var s_", i, " []byte")
		case protoreflect.BytesKind:
			g.P("	var b_", i, " []byte")
		}
	}

	g.P("	b := data")
	for i, f := range orderedFields {
		fnum := uint16(f.Desc.Number())
		if f.Desc.Kind() == protoreflect.BoolKind {
			tb := flatTagBytes(fnum, wire.WireBoolFalse)
			if len(tb) == 1 {
				g.P(fmt.Sprintf("	if len(b) >= 1 && (b[0]&^2) == 0x%02x {", tb[0]))
				g.P("		f_", i, " = (b[0] & 2) != 0")
				g.P("		b = b[1:]")
				g.P("	}")
			} else {
				g.P(fmt.Sprintf("	if len(b) >= 2 && (b[0]&^4) == 0x%02x && b[1] == 0x%02x {", tb[0], tb[1]))
				g.P("		f_", i, " = (b[0] & 4) != 0")
				g.P("		b = b[2:]")
				g.P("	}")
			}
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
			continue
		}

		tb := flatTagBytes(fnum, wireTypeForField(f))
		tl := len(tb)
		tagMatch := func(minBytes int) string {
			conds := []string{fmt.Sprintf("len(b) >= %d", minBytes)}
			for ti, bByte := range tb {
				conds = append(conds, fmt.Sprintf("b[%d] == 0x%02x", ti, bByte))
			}
			return strings.Join(conds, " && ")
		}

		switch f.Desc.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Int32Kind, protoreflect.Sint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		v, vn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if vn == 0 {")
			g.P("			return false")
			g.P("		}")
			switch f.Desc.Kind() {
			case protoreflect.Uint32Kind:
				g.P("		f_", i, " = uint32(v)")
			case protoreflect.Uint64Kind:
				g.P("		f_", i, " = v")
			case protoreflect.Int32Kind, protoreflect.Sint32Kind:
				g.P("		f_", i, " = int32(wire.DecodeZigZag(v))")
			case protoreflect.Int64Kind, protoreflect.Sint64Kind:
				g.P("		f_", i, " = wire.DecodeZigZag(v)")
			}
			g.P("		b = b[", tl, "+vn:]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Fixed32Kind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = binary.LittleEndian.Uint32(b[", tl, ":])")
			g.P("		b = b[", tl+4, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Sfixed32Kind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = int32(binary.LittleEndian.Uint32(b[", tl, ":]))")
			g.P("		b = b[", tl+4, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.FloatKind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = math.Float32frombits(binary.LittleEndian.Uint32(b[", tl, ":]))")
			g.P("		b = b[", tl+4, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Fixed64Kind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = binary.LittleEndian.Uint64(b[", tl, ":])")
			g.P("		b = b[", tl+8, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Sfixed64Kind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = int64(binary.LittleEndian.Uint64(b[", tl, ":]))")
			g.P("		b = b[", tl+8, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.DoubleKind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = math.Float64frombits(binary.LittleEndian.Uint64(b[", tl, ":]))")
			g.P("		b = b[", tl+8, ":]")
			g.P("	}")
			assignStmts = append(assignStmts, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.StringKind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		sLen, sn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if sn == 0 || sLen > uint64(len(b)-(", tl, "+sn)) {")
			g.P("			return false")
			g.P("		}")
			g.P("		end := ", tl, " + sn + int(sLen)")
			g.P("		s_", i, " = b[", tl, "+sn:end]")
			g.P("		b = b[end:]")
			g.P("	}")
			strFields = append(strFields, strFieldInfo{idx: i, field: f})
		case protoreflect.BytesKind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		bLen, bn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if bn == 0 || bLen > uint64(len(b)-(", tl, "+bn)) {")
			g.P("			return false")
			g.P("		}")
			g.P("		end := ", tl, " + bn + int(bLen)")
			g.P("		b_", i, " = b[", tl, "+bn:end:end]")
			g.P("		b = b[end:]")
			g.P("	}")
			bytesFields = append(bytesFields, strFieldInfo{idx: i, field: f})
		}
	}

	g.P("	if len(b) != 0 {")
	g.P("		return false")
	g.P("	}")

	if len(strFields) > 0 {
		var asciiChecks []string
		for _, sf := range strFields {
			asciiChecks = append(asciiChecks, fmt.Sprintf("!wire.IsASCII(s_%d)", sf.idx))
		}
		g.P("	if ", strings.Join(asciiChecks, " || "), " {")
		g.P("		return false")
		g.P("	}")
	}

	g.P("	_omnibufProtoState_", typeName, ".Reset(unsafe.Pointer(x), false)")
	for _, stmt := range assignStmts {
		g.P("	", stmt)
	}

	if len(strFields) >= 2 {
		var lenTerms []string
		for _, sf := range strFields {
			lenTerms = append(lenTerms, fmt.Sprintf("len(s_%d)", sf.idx))
		}
		g.P("	if zeroCopy {")
		for _, sf := range strFields {
			g.P("		x.", sf.field.GoName, " = wire.DecodeStr(s_", sf.idx, ", true)")
		}
		g.P("	} else if totalStr := ", strings.Join(lenTerms, " + "), "; totalStr > 0 && totalStr <= 256 {")
		g.P("		sb := make([]byte, totalStr)")
		g.P("		strOff := 0")
		for _, sf := range strFields {
			g.P("		strOff = wire.CopyBytesAt(sb, strOff, s_", sf.idx, ")")
		}
		g.P("		all := unsafe.String(&sb[0], totalStr)")
		g.P("		strOff = 0")
		for _, sf := range strFields {
			g.P("		if l := len(s_", sf.idx, "); l > 0 {")
			g.P("			x.", sf.field.GoName, " = all[strOff : strOff+l]")
			g.P("			strOff += l")
			g.P("		} else {")
			g.P(`			x.`, sf.field.GoName, ` = ""`)
			g.P("		}")
		}
		g.P("	} else {")
		for _, sf := range strFields {
			g.P("		x.", sf.field.GoName, " = string(s_", sf.idx, ")")
		}
		g.P("	}")
	} else if len(strFields) == 1 {
		sf := strFields[0]
		g.P("	x.", sf.field.GoName, " = wire.DecodeStr(s_", sf.idx, ", zeroCopy)")
	}

	if len(bytesFields) > 0 {
		g.P("	if zeroCopy {")
		for _, bf := range bytesFields {
			g.P("		if len(b_", bf.idx, ") > 0 {")
			g.P("			x.", bf.field.GoName, " = b_", bf.idx)
			g.P("		} else {")
			g.P("			x.", bf.field.GoName, " = nil")
			g.P("		}")
		}
		g.P("	} else {")
		for _, bf := range bytesFields {
			g.P("		if len(b_", bf.idx, ") > 0 {")
			g.P("			x.", bf.field.GoName, " = append([]byte(nil), b_", bf.idx, "...)")
			g.P("		} else {")
			g.P("			x.", bf.field.GoName, " = nil")
			g.P("		}")
		}
		g.P("	}")
	}

	g.P("	return true")
	g.P("}")
	g.P()
}
