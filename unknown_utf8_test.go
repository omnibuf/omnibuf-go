package omnibuf

import (
	"errors"
	"testing"

	"github.com/omnibuf/omnibuf-go/wire"
)

type unknownUTF8Target struct {
	ID uint32 `omnibuf:"1"`
}

func appendRawTagAndString(dst []byte, fnum uint32, raw []byte) []byte {
	dst = wire.AppendVarint(dst, (uint64(fnum)<<4)|uint64(wire.WireString))
	dst = wire.AppendVarint(dst, uint64(len(raw)))
	return append(dst, raw...)
}

func buildInvalidUTF8UnknownPackets() map[string][]byte {
	badUTF8 := []byte{0xff, 0xfe, 'x'}

	// 1. Unknown singular WireString on field #99.
	unknownStr := appendRawTagAndString(nil, 99, badUTF8)

	// 2. Known field #1 (uint32) arriving with mismatched WireString wire type.
	mismatchedStr := appendRawTagAndString(nil, 1, badUTF8)

	// 3. Unknown WireArray of WireString on field #99.
	var arrBody []byte
	arrBody = append(arrBody, wire.WireString)
	arrBody = wire.AppendVarint(arrBody, 1)
	arrBody = wire.AppendVarint(arrBody, uint64(len(badUTF8)))
	arrBody = append(arrBody, badUTF8...)
	unknownArr := wire.AppendVarint(nil, (99<<4)|uint64(wire.WireArray))
	unknownArr = wire.AppendVarint(unknownArr, uint64(len(arrBody)))
	unknownArr = append(unknownArr, arrBody...)

	// 4. Unknown WireMap<WireString, WireUint> with invalid UTF-8 key on field #99.
	var mapBody []byte
	mapBody = append(mapBody, wire.WireString, wire.WireUint)
	mapBody = wire.AppendVarint(mapBody, 1)
	mapBody = wire.AppendVarint(mapBody, uint64(len(badUTF8)))
	mapBody = append(mapBody, badUTF8...)
	mapBody = wire.AppendVarint(mapBody, 7)
	unknownMap := wire.AppendVarint(nil, (99<<4)|uint64(wire.WireMap))
	unknownMap = wire.AppendVarint(unknownMap, uint64(len(mapBody)))
	unknownMap = append(unknownMap, mapBody...)

	// 5. Unknown WireSubMsg containing an invalid UTF-8 WireString field.
	unknownSub := wire.AppendVarint(nil, (99<<4)|uint64(wire.WireSubMsg))
	unknownSub = wire.AppendVarint(unknownSub, uint64(len(unknownStr)))
	unknownSub = append(unknownSub, unknownStr...)

	return map[string][]byte{
		"unknown_wire_string":     unknownStr,
		"mismatched_wire_string":  mismatchedStr,
		"unknown_string_array":    unknownArr,
		"unknown_string_map":      unknownMap,
		"unknown_submsg_bad_utf8": unknownSub,
	}
}

func TestUnmarshalRejectsInvalidUTF8InUnknownAndMismatchedFields(t *testing.T) {
	for name, pkt := range buildInvalidUTF8UnknownPackets() {
		t.Run(name, func(t *testing.T) {
			var dst unknownUTF8Target
			err := Unmarshal(pkt, &dst)
			if err == nil {
				t.Fatalf("Unmarshal(%s) succeeded, want invalid UTF-8 error", name)
			}
			if !errors.Is(err, ErrInvalidUTF8) {
				t.Fatalf("Unmarshal(%s) err = %v, want ErrInvalidUTF8", name, err)
			}

			// Verify ValidateValue / ValidateValueWithMaxDepth directly as well.
			tag, tn := wire.DecodeVarint(pkt)
			if tn == 0 {
				t.Fatalf("invalid tag in %s", name)
			}
			wt := uint8(tag & 0x0F)
			if _, err := ValidateValue(pkt, tn, wt, 0); !errors.Is(err, ErrInvalidUTF8) {
				t.Fatalf("ValidateValue(%s) err = %v, want ErrInvalidUTF8", name, err)
			}
			if _, err := ValidateValueWithMaxDepth(pkt, tn, wt, 0, MaxNestingDepth); !errors.Is(err, ErrInvalidUTF8) {
				t.Fatalf("ValidateValueWithMaxDepth(%s) err = %v, want ErrInvalidUTF8", name, err)
			}
		})
	}
}
