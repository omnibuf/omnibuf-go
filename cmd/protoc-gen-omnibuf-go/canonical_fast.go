package main

import (
	"fmt"
	"strings"

	"github.com/omnibuf/omnibuf-go/wire"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func isCanonicalFastMessage(orderedFields []*protogen.Field) bool {
	if len(orderedFields) == 0 || len(orderedFields) > 32 {
		return false
	}
	for _, f := range orderedFields {
		if f.Desc.IsMap() || f.Oneof != nil {
			return false
		}
		if f.Desc.Number() < 1 || f.Desc.Number() > 1023 {
			return false
		}
		if f.Desc.IsList() {
			switch f.Desc.Kind() {
			case protoreflect.StringKind,
				protoreflect.Uint32Kind,
				protoreflect.Uint64Kind,
				protoreflect.MessageKind:
			default:
				return false
			}
			continue
		}
		switch f.Desc.Kind() {
		case protoreflect.BoolKind,
			protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Int32Kind, protoreflect.Sint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind,
			protoreflect.Fixed32Kind, protoreflect.Sfixed32Kind,
			protoreflect.Fixed64Kind, protoreflect.Sfixed64Kind,
			protoreflect.FloatKind, protoreflect.DoubleKind,
			protoreflect.StringKind, protoreflect.BytesKind,
			protoreflect.MessageKind:
		default:
			return false
		}
	}
	return true
}

// emitCanonicalFastUnmarshal emits a two-phase canonical-order UnmarshalOmniBuf for
// structured messages (scalars + supported arrays + submessages):
//   - Phase 1 scans ascending fields optionally (supporting both fully-populated and
//     arbitrarily sparse proto3 messages), validating all top-level tags, container
//     headers, counts, bounds, exact EOF, and 7-bit ASCII on singular strings and
//     string arrays without mutating x. Any out-of-order, duplicated, unknown, or
//     Field #0 tag, or non-ASCII byte, falls back cleanly to decodeOmniBuf with x untouched.
//   - Phase 2 resets proto state once, commits scalars (zeroing omitted ones), skips
//     omitted arrays/submessages on fresh structs (clearing stale values on reuse), and
//     runs tight array loops and submessage decoders (routing flat-scalar children
//     directly through unmarshalFlatFast).
func emitCanonicalFastUnmarshal(g *protogen.GeneratedFile, msg *protogen.Message, orderedFields []*protogen.Field) {
	typeName := msg.GoIdent.GoName

	g.P("// UnmarshalOmniBuf decodes data into ", typeName, " using generated canonical fast path with switch fallback.")
	g.P("func (x *", typeName, ") UnmarshalOmniBuf(data []byte, zeroCopy bool) error {")
	g.P("	if x == nil {")
	g.P(`		return fmt.Errorf("omnibuf: Unmarshal requires non-nil pointer")`)
	g.P("	}")

	type fieldRef struct {
		idx   int
		field *protogen.Field
	}
	var asciiSlices []string
	var strFields []fieldRef
	var bytesFields []fieldRef
	var scalarAssigns []string
	var complexFields []fieldRef

	// Declare zero-initialized locals so omitted fields reset cleanly on commit.
	for i, f := range orderedFields {
		if f.Desc.IsList() {
			g.P("	var body_", i, " []byte")
			g.P("	var cu_", i, " uint64")
			g.P("	var cn_", i, " int")
			g.P("	var has_", i, " bool")
			continue
		}
		switch f.Desc.Kind() {
		case protoreflect.BoolKind:
			g.P("	var f_", i, " bool")
		case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
			g.P("	var f_", i, " uint32")
		case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
			g.P("	var f_", i, " uint64")
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
			g.P("	var f_", i, " int32")
		case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
			g.P("	var f_", i, " int64")
		case protoreflect.FloatKind:
			g.P("	var f_", i, " float32")
		case protoreflect.DoubleKind:
			g.P("	var f_", i, " float64")
		case protoreflect.StringKind:
			g.P("	var s_", i, " []byte")
		case protoreflect.BytesKind:
			g.P("	var b_", i, " []byte")
		case protoreflect.MessageKind:
			g.P("	var sub_", i, " []byte")
			g.P("	var has_", i, " bool")
		}
	}

	// Phase 1: Pure read-only validation and container slicing.
	g.P("	b := data")
	g.P("	if len(b) == 0 {")
	g.P("		goto commit")
	g.P("	}")

	for i, f := range orderedFields {
		fnum := uint16(f.Desc.Number())
		lastField := i == len(orderedFields)-1

		if !f.Desc.IsList() && f.Desc.Kind() == protoreflect.BoolKind {
			tb := flatTagBytes(fnum, wire.WireBoolFalse)
			if len(tb) == 1 {
				g.P(fmt.Sprintf("	if len(b) >= 1 && (b[0]&^2) == 0x%02x {", tb[0]))
				g.P("		f_", i, " = (b[0] & 2) != 0")
				g.P("		b = b[1:]")
			} else {
				g.P(fmt.Sprintf("	if len(b) >= 2 && (b[0]&^4) == 0x%02x && b[1] == 0x%02x {", tb[0], tb[1]))
				g.P("		f_", i, " = (b[0] & 4) != 0")
				g.P("		b = b[2:]")
			}
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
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

		if f.Desc.IsList() {
			var elemWT string
			switch f.Desc.Kind() {
			case protoreflect.StringKind:
				elemWT = "wire.WireString"
			case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
				elemWT = "wire.WireUint"
			case protoreflect.MessageKind:
				elemWT = "wire.WireSubMsg"
			}
			g.P("	if ", tagMatch(tl+3), " {")
			g.P("		aLen, an := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if an == 0 || aLen > uint64(len(b)-(", tl, "+an)) {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		end := ", tl, " + an + int(aLen)")
			g.P("		body := b[", tl, "+an:end]")
			g.P("		if len(body) < 2 || body[0] != ", elemWT, " {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		cu, cn := wire.DecodeVarint(body[1:])")
			g.P("		if cn == 0 || cu > uint64(len(body)-(1+cn)) {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		body_", i, ", cu_", i, ", cn_", i, ", has_", i, " = body, cu, cn, true")
			g.P("		b = b[end:]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			if f.Desc.Kind() == protoreflect.StringKind {
				asciiSlices = append(asciiSlices, fmt.Sprintf("body_%d", i))
			}
			complexFields = append(complexFields, fieldRef{idx: i, field: f})
			continue
		}

		switch f.Desc.Kind() {
		case protoreflect.Uint32Kind, protoreflect.Uint64Kind,
			protoreflect.Int32Kind, protoreflect.Sint32Kind,
			protoreflect.Int64Kind, protoreflect.Sint64Kind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		v, vn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if vn == 0 {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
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
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Fixed32Kind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = binary.LittleEndian.Uint32(b[", tl, ":])")
			g.P("		b = b[", tl+4, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Sfixed32Kind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = int32(binary.LittleEndian.Uint32(b[", tl, ":]))")
			g.P("		b = b[", tl+4, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.FloatKind:
			g.P("	if ", tagMatch(tl+4), " {")
			g.P("		f_", i, " = math.Float32frombits(binary.LittleEndian.Uint32(b[", tl, ":]))")
			g.P("		b = b[", tl+4, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Fixed64Kind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = binary.LittleEndian.Uint64(b[", tl, ":])")
			g.P("		b = b[", tl+8, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.Sfixed64Kind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = int64(binary.LittleEndian.Uint64(b[", tl, ":]))")
			g.P("		b = b[", tl+8, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.DoubleKind:
			g.P("	if ", tagMatch(tl+8), " {")
			g.P("		f_", i, " = math.Float64frombits(binary.LittleEndian.Uint64(b[", tl, ":]))")
			g.P("		b = b[", tl+8, ":]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			scalarAssigns = append(scalarAssigns, fmt.Sprintf("x.%s = f_%d", f.GoName, i))
		case protoreflect.StringKind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		sLen, sn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if sn == 0 || sLen > uint64(len(b)-(", tl, "+sn)) {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		end := ", tl, " + sn + int(sLen)")
			g.P("		s_", i, " = b[", tl, "+sn:end]")
			g.P("		b = b[end:]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			asciiSlices = append(asciiSlices, fmt.Sprintf("s_%d", i))
			strFields = append(strFields, fieldRef{idx: i, field: f})
		case protoreflect.BytesKind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		bLen, bn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if bn == 0 || bLen > uint64(len(b)-(", tl, "+bn)) {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		end := ", tl, " + bn + int(bLen)")
			g.P("		b_", i, " = b[", tl, "+bn:end:end]")
			g.P("		b = b[end:]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			bytesFields = append(bytesFields, fieldRef{idx: i, field: f})
		case protoreflect.MessageKind:
			g.P("	if ", tagMatch(tl+1), " {")
			g.P("		subLen, sn := wire.DecodeVarint(b[", tl, ":])")
			g.P("		if sn == 0 || subLen > uint64(len(b)-(", tl, "+sn)) {")
			g.P("			return x.decodeOmniBuf(data, zeroCopy, 0, false)")
			g.P("		}")
			g.P("		end := ", tl, " + sn + int(subLen)")
			g.P("		sub_", i, ", has_", i, " = b[", tl, "+sn:end], true")
			g.P("		b = b[end:]")
			if !lastField {
				g.P("		if len(b) == 0 {")
				g.P("			goto done")
				g.P("		}")
			}
			g.P("	}")
			complexFields = append(complexFields, fieldRef{idx: i, field: f})
		}
	}

	g.P("	if len(b) != 0 {")
	g.P("		return x.decodeOmniBuf(data, zeroCopy, 0, false)")
	g.P("	}")
	if len(orderedFields) > 1 {
		g.P("done:")
	}

	if len(asciiSlices) > 0 {
		var checks []string
		for _, sl := range asciiSlices {
			checks = append(checks, fmt.Sprintf("!wire.IsASCII(%s)", sl))
		}
		g.P("	if ", strings.Join(checks, " || "), " {")
		g.P("		return x.decodeOmniBuf(data, zeroCopy, 0, false)")
		g.P("	}")
	}

	// Phase 2: Commit into x.
	g.P("commit:")
	g.P("	_omnibufProtoState_", typeName, ".Reset(unsafe.Pointer(x), false)")
	for _, stmt := range scalarAssigns {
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

	for _, cf := range complexFields {
		i := cf.idx
		f := cf.field
		if f.Desc.IsList() {
			switch f.Desc.Kind() {
			case protoreflect.StringKind:
				g.P("	if has_", i, " {")
				g.P("		body := body_", i)
				g.P("		count := int(cu_", i, ")")
				g.P("		p := 1 + cn_", i)
				g.P("		bLen := len(body)")
				g.P("		oldSlice := x.", f.GoName)
				g.P("		oldLen := len(oldSlice)")
				g.P("		reused := false")
				g.P("		if cap(oldSlice) < count {")
				g.P("			x.", f.GoName, " = make([]string, count)")
				g.P("		} else {")
				g.P("			x.", f.GoName, " = oldSlice[:count]")
				g.P("			reused = true")
				g.P("		}")
				g.P("		dst := x.", f.GoName)
				g.P("		if zeroCopy {")
				g.P("			for i := 0; i < count; i++ {")
				g.P("				if p >= bLen {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				var l int")
				g.P("				if lb := body[p]; (lb & 1) != 0 {")
				g.P("					l = int(lb >> 1)")
				g.P("					p++")
				g.P("				} else {")
				g.P("					lu, ln := wire.DecodeVarint(body[p:])")
				g.P("					if ln == 0 || lu > uint64(bLen-(p+ln)) {")
				g.P("						if reused {")
				g.P("							clear(oldSlice[:max(oldLen, count)])")
				g.P("							x.", f.GoName, " = oldSlice[:0]")
				g.P("						}")
				g.P(`						return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("					}")
				g.P("					l = int(lu)")
				g.P("					p += ln")
				g.P("				}")
				g.P("				if l > bLen-p {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				if l > 0 {")
				g.P("					dst[i] = unsafe.String(&body[p], l)")
				g.P("					p += l")
				g.P("				} else {")
				g.P(`					dst[i] = ""`)
				g.P("				}")
				g.P("			}")
				g.P("		} else if remBytes := bLen - p; count >= 2 && remBytes > 0 && remBytes <= 256 {")
				g.P("			sb := make([]byte, remBytes)")
				g.P("			strOff := 0")
				g.P("			all := unsafe.String(&sb[0], remBytes)")
				g.P("			for i := 0; i < count; i++ {")
				g.P("				if p >= bLen {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				var l int")
				g.P("				if lb := body[p]; (lb & 1) != 0 {")
				g.P("					l = int(lb >> 1)")
				g.P("					p++")
				g.P("				} else {")
				g.P("					lu, ln := wire.DecodeVarint(body[p:])")
				g.P("					if ln == 0 || lu > uint64(bLen-(p+ln)) {")
				g.P("						if reused {")
				g.P("							clear(oldSlice[:max(oldLen, count)])")
				g.P("							x.", f.GoName, " = oldSlice[:0]")
				g.P("						}")
				g.P(`						return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("					}")
				g.P("					l = int(lu)")
				g.P("					p += ln")
				g.P("				}")
				g.P("				if l > bLen-p {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				if l > 0 {")
				g.P("					nextOff := wire.CopyBytesAt(sb, strOff, body[p:p+l])")
				g.P("					dst[i] = all[strOff:nextOff]")
				g.P("					strOff = nextOff")
				g.P("					p += l")
				g.P("				} else {")
				g.P(`					dst[i] = ""`)
				g.P("				}")
				g.P("			}")
				g.P("		} else {")
				g.P("			for i := 0; i < count; i++ {")
				g.P("				if p >= bLen {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				var l int")
				g.P("				if lb := body[p]; (lb & 1) != 0 {")
				g.P("					l = int(lb >> 1)")
				g.P("					p++")
				g.P("				} else {")
				g.P("					lu, ln := wire.DecodeVarint(body[p:])")
				g.P("					if ln == 0 || lu > uint64(bLen-(p+ln)) {")
				g.P("						if reused {")
				g.P("							clear(oldSlice[:max(oldLen, count)])")
				g.P("							x.", f.GoName, " = oldSlice[:0]")
				g.P("						}")
				g.P(`						return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("					}")
				g.P("					l = int(lu)")
				g.P("					p += ln")
				g.P("				}")
				g.P("				if l > bLen-p {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid string element")`)
				g.P("				}")
				g.P("				dst[i] = string(body[p : p+l])")
				g.P("				p += l")
				g.P("			}")
				g.P("		}")
				g.P("		if p != bLen {")
				g.P("			if reused {")
				g.P("				clear(oldSlice[:max(oldLen, count)])")
				g.P("				x.", f.GoName, " = oldSlice[:0]")
				g.P("			}")
				g.P(`			return fmt.Errorf("omnibuf: string array trailing bytes")`)
				g.P("		}")
				g.P("		if reused && count < oldLen {")
				g.P("			clear(oldSlice[count:oldLen])")
				g.P("		}")
				g.P("	} else if len(x.", f.GoName, ") != 0 {")
				g.P("		clear(x.", f.GoName, ")")
				g.P("		x.", f.GoName, " = x.", f.GoName, "[:0]")
				g.P("	}")

			case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
				goElem := "uint32"
				errName := "uint32"
				if f.Desc.Kind() == protoreflect.Uint64Kind {
					goElem = "uint64"
					errName = "uint64"
				}
				g.P("	if has_", i, " {")
				g.P("		body := body_", i)
				g.P("		count := int(cu_", i, ")")
				g.P("		p := 1 + cn_", i)
				g.P("		bLen := len(body)")
				g.P("		if cap(x.", f.GoName, ") < count {")
				g.P("			x.", f.GoName, " = make([]", goElem, ", count)")
				g.P("		} else {")
				g.P("			x.", f.GoName, " = x.", f.GoName, "[:count]")
				g.P("		}")
				g.P("		dst := x.", f.GoName)
				g.P("		for i := 0; i < count; i++ {")
				g.P("			if p >= bLen {")
				g.P(fmt.Sprintf(`				return fmt.Errorf("omnibuf: invalid %s element")`, errName))
				g.P("			}")
				g.P("			b0 := body[p]")
				g.P("			if (b0 & 1) != 0 {")
				g.P("				dst[i] = ", goElem, "(b0 >> 1)")
				g.P("				p++")
				g.P("			} else if (b0 & 2) != 0 {")
				g.P("				if p+2 > bLen {")
				g.P(fmt.Sprintf(`					return fmt.Errorf("omnibuf: invalid %s element")`, errName))
				g.P("				}")
				g.P("				dst[i] = ", goElem, "(binary.LittleEndian.Uint16(body[p:]) >> 2)")
				g.P("				p += 2")
				g.P("			} else if (b0 & 4) != 0 {")
				g.P("				if p+4 > bLen {")
				g.P(fmt.Sprintf(`					return fmt.Errorf("omnibuf: invalid %s element")`, errName))
				g.P("				}")
				g.P("				dst[i] = ", goElem, "(binary.LittleEndian.Uint32(body[p:]) >> 3)")
				g.P("				p += 4")
				g.P("			} else if b0 == 0 && p+9 <= bLen {")
				g.P("				dst[i] = ", goElem, "(binary.LittleEndian.Uint64(body[p+1:]))")
				g.P("				p += 9")
				g.P("			} else {")
				g.P(fmt.Sprintf(`				return fmt.Errorf("omnibuf: invalid %s element")`, errName))
				g.P("			}")
				g.P("		}")
				g.P("		if p != bLen {")
				g.P(fmt.Sprintf(`			return fmt.Errorf("omnibuf: %s array trailing bytes")`, errName))
				g.P("		}")
				g.P("	} else if len(x.", f.GoName, ") != 0 {")
				g.P("		x.", f.GoName, " = x.", f.GoName, "[:0]")
				g.P("	}")

			case protoreflect.MessageKind:
				elemType := f.Message.GoIdent.GoName
				childFlat := isSamePkgFlatScalar(msg, f.Message)
				g.P("	if has_", i, " {")
				g.P("		body := body_", i)
				g.P("		count := int(cu_", i, ")")
				g.P("		p := 1 + cn_", i)
				g.P("		bLen := len(body)")
				g.P("		oldSlice := x.", f.GoName)
				g.P("		oldLen := len(oldSlice)")
				g.P("		reused := false")
				g.P("		if cap(oldSlice) < count {")
				g.P("			if _, ok := wire.CountSubMsgArrElems(body); !ok {")
				g.P(`				return fmt.Errorf("omnibuf: invalid submsg array")`)
				g.P("			}")
				g.P("			slab := make([]", elemType, ", count)")
				g.P("			next := make([]*", elemType, ", count)")
				g.P("			for i := 0; i < count; i++ {")
				g.P("				next[i] = &slab[i]")
				g.P("			}")
				g.P("			x.", f.GoName, " = next")
				g.P("		} else {")
				g.P("			x.", f.GoName, " = oldSlice[:count]")
				g.P("			reused = true")
				g.P("		}")
				g.P("		dst := x.", f.GoName)
				g.P("		for i := 0; i < count; i++ {")
				g.P("			var el int")
				g.P("			if p < bLen && (body[p]&1) != 0 {")
				g.P("				el = int(body[p] >> 1)")
				g.P("				p++")
				g.P("			} else {")
				g.P("				elu, en := wire.DecodeVarint(body[p:])")
				g.P("				if en == 0 || elu > uint64(bLen-(p+en)) {")
				g.P("					if reused {")
				g.P("						clear(oldSlice[:max(oldLen, count)])")
				g.P("						x.", f.GoName, " = oldSlice[:0]")
				g.P("					}")
				g.P(`					return fmt.Errorf("omnibuf: invalid submsg elem length")`)
				g.P("				}")
				g.P("				el = int(elu)")
				g.P("				p += en")
				g.P("			}")
				g.P("			if el > bLen-p {")
				g.P("				if reused {")
				g.P("					clear(oldSlice[:max(oldLen, count)])")
				g.P("					x.", f.GoName, " = oldSlice[:0]")
				g.P("				}")
				g.P(`				return fmt.Errorf("omnibuf: invalid submsg elem length")`)
				g.P("			}")
				g.P("			elem := dst[i]")
				g.P("			if elem == nil {")
				g.P("				elem = new(", elemType, ")")
				g.P("				dst[i] = elem")
				g.P("			}")
				if childFlat {
					g.P("			if !elem.unmarshalFlatFast(body[p:p+el], zeroCopy) {")
					g.P("				if err := elem.decodeOmniBuf(body[p:p+el], zeroCopy, 2, false); err != nil {")
					g.P("					if reused {")
					g.P("						clear(oldSlice[:max(oldLen, count)])")
					g.P("						x.", f.GoName, " = oldSlice[:0]")
					g.P("					}")
					g.P("					return err")
					g.P("				}")
					g.P("			}")
				} else {
					g.P("			if err := elem.decodeOmniBuf(body[p:p+el], zeroCopy, 2, false); err != nil {")
					g.P("				if reused {")
					g.P("					clear(oldSlice[:max(oldLen, count)])")
					g.P("					x.", f.GoName, " = oldSlice[:0]")
					g.P("				}")
					g.P("				return err")
					g.P("			}")
				}
				g.P("			p += el")
				g.P("		}")
				g.P("		if p != bLen {")
				g.P("			if reused {")
				g.P("				clear(oldSlice[:max(oldLen, count)])")
				g.P("				x.", f.GoName, " = oldSlice[:0]")
				g.P("			}")
				g.P(`			return fmt.Errorf("omnibuf: submsg array trailing bytes")`)
				g.P("		}")
				g.P("		if reused && count < oldLen {")
				g.P("			clear(oldSlice[count:oldLen])")
				g.P("		}")
				g.P("	} else if len(x.", f.GoName, ") != 0 {")
				g.P("		clear(x.", f.GoName, ")")
				g.P("		x.", f.GoName, " = x.", f.GoName, "[:0]")
				g.P("	}")
			}
			continue
		}

		// Singular submessage
		subType := f.Message.GoIdent.GoName
		g.P("	if has_", i, " {")
		g.P("		if x.", f.GoName, " == nil {")
		g.P("			x.", f.GoName, " = new(", subType, ")")
		g.P("			if len(sub_", i, ") > 0 {")
		if isSamePkgFlatScalar(msg, f.Message) {
			g.P("				if !x.", f.GoName, ".unmarshalFlatFast(sub_", i, ", zeroCopy) {")
			g.P("					if err := x.", f.GoName, ".decodeOmniBuf(sub_", i, ", zeroCopy, 1, false); err != nil {")
			g.P("						return err")
			g.P("					}")
			g.P("				}")
		} else {
			g.P("				if err := x.", f.GoName, ".decodeOmniBuf(sub_", i, ", zeroCopy, 1, false); err != nil {")
			g.P("					return err")
			g.P("				}")
		}
		g.P("			}")
		g.P("		} else {")
		if isSamePkgFlatScalar(msg, f.Message) {
			g.P("			if !x.", f.GoName, ".unmarshalFlatFast(sub_", i, ", zeroCopy) {")
			g.P("				if err := x.", f.GoName, ".decodeOmniBuf(sub_", i, ", zeroCopy, 1, false); err != nil {")
			g.P("					return err")
			g.P("				}")
			g.P("			}")
		} else {
			g.P("			if err := x.", f.GoName, ".decodeOmniBuf(sub_", i, ", zeroCopy, 1, false); err != nil {")
			g.P("				return err")
			g.P("			}")
		}
		g.P("		}")
		g.P("	} else if x.", f.GoName, " != nil {")
		g.P("		x.", f.GoName, " = nil")
		g.P("	}")
	}

	g.P("	return nil")
	g.P("}")
	g.P()
}
