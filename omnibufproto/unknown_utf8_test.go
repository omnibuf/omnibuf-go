package omnibufproto_test

import (
	"errors"
	"testing"

	"github.com/omnibuf/omnibuf-go"
	"github.com/omnibuf/omnibuf-go/omnibufproto"
	"github.com/omnibuf/omnibuf-go/omnibufproto/internal/pb"
	"github.com/omnibuf/omnibuf-go/wire"
)

func buildUnknownInvalidUTF8Cases() map[string][]byte {
	badUTF8 := []byte{0xff, 0xfe, 'a'}

	appendStrField := func(dst []byte, fnum uint32, raw []byte) []byte {
		dst = wire.AppendVarint(dst, (uint64(fnum)<<4)|uint64(wire.WireString))
		dst = wire.AppendVarint(dst, uint64(len(raw)))
		return append(dst, raw...)
	}

	unknownStr := appendStrField(nil, 99, badUTF8)
	mismatchedStr := appendStrField(nil, 1, badUTF8)

	var arrBody []byte
	arrBody = append(arrBody, wire.WireString)
	arrBody = wire.AppendVarint(arrBody, 1)
	arrBody = wire.AppendVarint(arrBody, uint64(len(badUTF8)))
	arrBody = append(arrBody, badUTF8...)
	unknownArr := wire.AppendVarint(nil, (99<<4)|uint64(wire.WireArray))
	unknownArr = wire.AppendVarint(unknownArr, uint64(len(arrBody)))
	unknownArr = append(unknownArr, arrBody...)

	var mapBody []byte
	mapBody = append(mapBody, wire.WireString, wire.WireUint)
	mapBody = wire.AppendVarint(mapBody, 1)
	mapBody = wire.AppendVarint(mapBody, uint64(len(badUTF8)))
	mapBody = append(mapBody, badUTF8...)
	mapBody = wire.AppendVarint(mapBody, 42)
	unknownMap := wire.AppendVarint(nil, (99<<4)|uint64(wire.WireMap))
	unknownMap = wire.AppendVarint(unknownMap, uint64(len(mapBody)))
	unknownMap = append(unknownMap, mapBody...)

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

func TestProtoAndGeneratedRejectInvalidUTF8InUnknownFields(t *testing.T) {
	for name, pkt := range buildUnknownInvalidUTF8Cases() {
		t.Run(name, func(t *testing.T) {
			// 1. protoreflect decoder via omnibufproto.Unmarshal.
			var prMsg pb.PeerUpdate
			if err := omnibufproto.Unmarshal(pkt, prMsg.ProtoReflect()); !errors.Is(err, omnibuf.ErrInvalidUTF8) {
				t.Fatalf("omnibufproto.Unmarshal(protoreflect, %s) err = %v, want ErrInvalidUTF8", name, err)
			}

			// 2. Generated UnmarshalOmniBuf on PeerUpdate (canonical fast path + fallback).
			for _, zc := range []bool{false, true} {
				var genPeer pb.PeerUpdate
				if err := genPeer.UnmarshalOmniBuf(pkt, zc); !errors.Is(err, omnibuf.ErrInvalidUTF8) {
					t.Fatalf("PeerUpdate.UnmarshalOmniBuf(%s, zc=%v) err = %v, want ErrInvalidUTF8", name, zc, err)
				}

				// 3. Generated UnmarshalOmniBuf on TestAllTypes (switch decoder).
				var genAll pb.TestAllTypes
				if err := genAll.UnmarshalOmniBuf(pkt, zc); !errors.Is(err, omnibuf.ErrInvalidUTF8) {
					t.Fatalf("TestAllTypes.UnmarshalOmniBuf(%s, zc=%v) err = %v, want ErrInvalidUTF8", name, zc, err)
				}
			}
		})
	}
}
