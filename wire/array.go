package wire

import (
	"encoding/binary"
	"math"
	"slices"
	"unsafe"
)

// ParseArrayHeader reads [ElementType][Count] and bounds the count before any
// allocation. Booleans use WireBoolFalse as their element descriptor and one
// byte (0 or 1) per value. WireBoolTrue is a field-tag literal, not a value type.
func ParseArrayHeader(body []byte) (elem uint8, count, pos int, ok bool) {
	if len(body) < 2 {
		return 0, 0, 0, false
	}
	elem = body[0]
	if elem > 15 || elem == WireBoolTrue {
		return 0, 0, 0, false
	}
	c, n := DecodeVarint(body[1:])
	if n == 0 {
		return 0, 0, 0, false
	}
	pos = 1 + n
	remaining := len(body) - pos
	width := 0
	switch elem {
	case WireBoolFalse:
		width = 1
	case WireFixed32, WireFloat32, WireSfixed32:
		width = 4
	case WireFixed64, WireFloat64, WireSfixed64:
		width = 8
	}
	if width > 0 {
		if remaining%width != 0 || c != uint64(remaining/width) {
			return 0, 0, 0, false
		}
	} else if (c == 0 && remaining != 0) || c > uint64(remaining) {
		return 0, 0, 0, false
	}
	return elem, int(c), pos, true
}

// GrowCapacity returns a capacity for an expanding decoded array. Fresh arrays
// allocate exactly once; fragmented arrays grow geometrically to bound copying.
// current must be nonnegative, and required must be at least current.
func GrowCapacity(current, required int) int {
	if current <= int(^uint(0)>>1)/2 && current*2 > required {
		return current * 2
	}
	return required
}

func growSlice[T any](dst []T, add int) ([]T, int) {
	start := len(dst)
	total := start + add
	if cap(dst) < total || dst == nil {
		next := make([]T, total, GrowCapacity(cap(dst), total))
		copy(next, dst)
		return next, start
	}
	return dst[:total], start
}

type intOrUint interface {
	~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uint | ~int8 | ~int16 | ~int32 | ~int64 | ~int
}

// AppendArrayHeader starts a container and returns its reserved length position.
func AppendArrayHeader(dst []byte, elem uint8, count int) ([]byte, int) {
	pos := len(dst)
	dst = append(dst, 0, 0, elem)
	return AppendVarint(dst, uint64(count)), pos
}
func EncodeStringArr(dst []byte, items []string) []byte {
	p := len(dst)
	dst = append(dst, 0, 0, WireString)
	dst = AppendVarint(dst, uint64(len(items)))
	for _, v := range items {
		dst = AppendVarint(dst, uint64(len(v)))
		dst = append(dst, v...)
	}
	if d := len(dst) - p; d <= 16385 {
		binary.LittleEndian.PutUint16(dst[p:], uint16(d<<2-6))
		return dst
	}
	return BackpatchContainerLen(dst, p)
}
func EncodeBytesArr(dst []byte, items [][]byte) []byte {
	p := len(dst)
	dst = append(dst, 0, 0, WireBytes)
	dst = AppendVarint(dst, uint64(len(items)))
	for _, v := range items {
		dst = AppendVarint(dst, uint64(len(v)))
		dst = append(dst, v...)
	}
	if d := len(dst) - p; d <= 16385 {
		binary.LittleEndian.PutUint16(dst[p:], uint16(d<<2-6))
		return dst
	}
	return BackpatchContainerLen(dst, p)
}
func EncodeBoolArr(dst []byte, items []bool) []byte {
	dst = appendFixedArrHeader(dst, WireBoolFalse, len(items), 1)
	if len(items) == 0 {
		return dst
	}
	raw := unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items))
	return append(dst, raw...)
}
func EncodeUintArr[T intOrUint](dst []byte, items []T) []byte {
	p := len(dst)
	dst = append(dst, 0, 0, WireUint)
	dst = AppendVarint(dst, uint64(len(items)))
	for _, v := range items {
		dst = AppendVarint(dst, uint64(v))
	}
	if d := len(dst) - p; d <= 16385 {
		binary.LittleEndian.PutUint16(dst[p:], uint16(d<<2-6))
		return dst
	}
	return BackpatchContainerLen(dst, p)
}
func EncodeSintArr[T intOrUint](dst []byte, items []T) []byte {
	p := len(dst)
	dst = append(dst, 0, 0, WireSint)
	dst = AppendVarint(dst, uint64(len(items)))
	for _, v := range items {
		dst = AppendVarint(dst, EncodeZigZag(int64(v)))
	}
	if d := len(dst) - p; d <= 16385 {
		binary.LittleEndian.PutUint16(dst[p:], uint16(d<<2-6))
		return dst
	}
	return BackpatchContainerLen(dst, p)
}

// appendFixedArrHeader pre-grows dst and writes [ContainerLen][elem][Count] for a
// fixed-width array with known payload size, avoiding any post-write backpatch shift.
func appendFixedArrHeader(dst []byte, elem uint8, count, elemSize int) []byte {
	bodyLen := 1 + VarintSize(uint64(count)) + count*elemSize
	if bodyLen <= Max2BContainerLen {
		dst = slices.Grow(dst, 2+bodyLen)
		v := uint16(bodyLen<<2) | 2
		dst = append(dst, byte(v), byte(v>>8), elem)
	} else {
		dst = slices.Grow(dst, VarintSize(uint64(bodyLen))+bodyLen)
		dst = AppendVarint(dst, uint64(bodyLen))
		dst = append(dst, elem)
	}
	return AppendVarint(dst, uint64(count))
}

func EncodeFixed32Arr[T intOrUint](dst []byte, items []T, elem uint8) []byte {
	dst = appendFixedArrHeader(dst, elem, len(items), 4)
	if len(items) == 0 {
		return dst
	}
	if isLittleEndian && unsafe.Sizeof(T(0)) == 4 {
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items)*4)
		return append(dst, raw...)
	}
	for _, v := range items {
		dst = binary.LittleEndian.AppendUint32(dst, uint32(v))
	}
	return dst
}
func EncodeFixed64Arr[T intOrUint](dst []byte, items []T, elem uint8) []byte {
	dst = appendFixedArrHeader(dst, elem, len(items), 8)
	if len(items) == 0 {
		return dst
	}
	if isLittleEndian && unsafe.Sizeof(T(0)) == 8 {
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items)*8)
		return append(dst, raw...)
	}
	for _, v := range items {
		dst = binary.LittleEndian.AppendUint64(dst, uint64(v))
	}
	return dst
}
func EncodeFloat32Arr(dst []byte, items []float32) []byte {
	dst = appendFixedArrHeader(dst, WireFloat32, len(items), 4)
	if len(items) == 0 {
		return dst
	}
	if isLittleEndian {
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items)*4)
		return append(dst, raw...)
	}
	for _, v := range items {
		dst = binary.LittleEndian.AppendUint32(dst, math.Float32bits(v))
	}
	return dst
}
func EncodeFloat64Arr(dst []byte, items []float64) []byte {
	dst = appendFixedArrHeader(dst, WireFloat64, len(items), 8)
	if len(items) == 0 {
		return dst
	}
	if isLittleEndian {
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&items[0])), len(items)*8)
		return append(dst, raw...)
	}
	for _, v := range items {
		dst = binary.LittleEndian.AppendUint64(dst, math.Float64bits(v))
	}
	return dst
}

func AppendStringArrBody(dst []string, body []byte, zeroCopy bool) ([]string, bool) {
	if len(body) < 2 || body[0] != WireString {
		return nil, false
	}
	cu, n := DecodeVarint(body[1:])
	p := 1 + n
	if n == 0 || cu > uint64(len(body)-p) {
		return nil, false
	}
	c := int(cu)
	dst, start := growSlice(dst, c)
	if c >= 4 && len(body)-p >= 32 && isASCIIBulk(body[p:]) {
		for i := 0; i < c; i++ {
			if p >= len(body) {
				return nil, false
			}
			b0 := body[p]
			var l int
			if b0&1 != 0 {
				l = int(b0 >> 1)
				p++
			} else {
				lu, n := DecodeVarint(body[p:])
				if n == 0 || lu > uint64(len(body)-p-n) {
					return nil, false
				}
				l = int(lu)
				p += n
			}
			if l > len(body)-p {
				return nil, false
			}
			dst[start+i] = DecodeStr(body[p:p+l], zeroCopy)
			p += l
		}
		return dst, p == len(body)
	}
	for i := 0; i < c; i++ {
		l, n := DecodeVarint(body[p:])
		if n == 0 || l > uint64(len(body)-p-n) {
			return nil, false
		}
		p += n
		if !ValidUTF8(body[p : p+int(l)]) {
			return nil, false
		}
		dst[start+i] = DecodeStr(body[p:p+int(l)], zeroCopy)
		p += int(l)
	}
	return dst, p == len(body)
}
func AppendBytesArrBody(dst [][]byte, body []byte, zeroCopy bool) ([][]byte, bool) {
	if len(body) < 2 || body[0] != WireBytes {
		return nil, false
	}
	cu, n := DecodeVarint(body[1:])
	p := 1 + n
	if n == 0 || cu > uint64(len(body)-p) {
		return nil, false
	}
	c := int(cu)
	dst, start := growSlice(dst, c)
	for i := 0; i < c; i++ {
		l, n := DecodeVarint(body[p:])
		if n == 0 || l > uint64(len(body)-p-n) {
			return nil, false
		}
		p += n
		end := p + int(l)
		v := body[p:end:end]
		if !zeroCopy {
			v = append([]byte{}, v...)
		}
		dst[start+i] = v
		p = end
	}
	return dst, p == len(body)
}
func AppendBoolArrBody(dst []bool, body []byte) ([]bool, bool) {
	e, c, p, ok := ParseArrayHeader(body)
	if !ok || e != WireBoolFalse {
		return nil, false
	}
	if c == 0 {
		dst, _ = growSlice(dst, 0)
		return dst, true
	}
	if !validBoolBytes(body[p : p+c]) {
		return nil, false
	}
	dst, start := growSlice(dst, c)
	out := unsafe.Slice((*byte)(unsafe.Pointer(&dst[start])), c)
	copy(out, body[p:p+c])
	return dst, true
}
func AppendUintArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	if len(body) < 2 || body[0] != WireUint {
		return nil, false
	}
	cu, n := DecodeVarint(body[1:])
	p := 1 + n
	if n == 0 || cu > uint64(len(body)-p) {
		return nil, false
	}
	c := int(cu)
	dst, start := growSlice(dst, c)
	i := 0
	if c >= 8 {
		if u32s, ok := any(dst[start:]).([]uint32); ok {
			for i < c {
				if c-i >= 8 && len(body)-p >= 8 && body[p]&1 != 0 {
					if k := decode1BVarintsUint32(body[p:], u32s[i:]); k > 0 {
						p += k
						i += k
						continue
					}
				}
				v, vn := DecodeVarint(body[p:])
				if vn == 0 {
					return nil, false
				}
				p += vn
				u32s[i] = uint32(v)
				i++
			}
			return dst, p == len(body)
		}
	}
	for ; i < c; i++ {
		v, vn := DecodeVarint(body[p:])
		if vn == 0 {
			return nil, false
		}
		p += vn
		dst[start+i] = T(v)
	}
	return dst, p == len(body)
}
func AppendSintArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	if len(body) < 2 || body[0] != WireSint {
		return nil, false
	}
	cu, n := DecodeVarint(body[1:])
	p := 1 + n
	if n == 0 || cu > uint64(len(body)-p) {
		return nil, false
	}
	c := int(cu)
	dst, start := growSlice(dst, c)
	i := 0
	if c >= 8 {
		if i32s, ok := any(dst[start:]).([]int32); ok {
			for i < c {
				if c-i >= 8 && len(body)-p >= 8 && body[p]&1 != 0 {
					if k := decode1BVarintsInt32(body[p:], i32s[i:]); k > 0 {
						p += k
						i += k
						continue
					}
				}
				v, vn := DecodeVarint(body[p:])
				if vn == 0 {
					return nil, false
				}
				p += vn
				i32s[i] = int32(DecodeZigZag(v))
				i++
			}
			return dst, p == len(body)
		}
	}
	for ; i < c; i++ {
		v, vn := DecodeVarint(body[p:])
		if vn == 0 {
			return nil, false
		}
		p += vn
		dst[start+i] = T(DecodeZigZag(v))
	}
	return dst, p == len(body)
}
func AppendFixed32ArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	return AppendFixed32ArrBodyAs(dst, body, WireFixed32)
}

func AppendSfixed32ArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	return AppendFixed32ArrBodyAs(dst, body, WireSfixed32)
}

func AppendFixed32ArrBodyAs[T intOrUint](dst []T, body []byte, elem uint8) ([]T, bool) {
	if elem != WireFixed32 && elem != WireSfixed32 && elem != WireFloat32 {
		return nil, false
	}
	e, c, p, ok := ParseArrayHeader(body)
	if !ok || e != elem {
		return nil, false
	}
	dst, start := growSlice(dst, c)
	if c == 0 {
		return dst, true
	}
	if isLittleEndian && unsafe.Sizeof(T(0)) == 4 {
		out := unsafe.Slice((*byte)(unsafe.Pointer(&dst[start])), c*4)
		copy(out, body[p:p+c*4])
		return dst, true
	}
	for i := 0; i < c; i++ {
		v := binary.LittleEndian.Uint32(body[p:])
		p += 4
		if e == WireSfixed32 {
			dst[start+i] = T(int32(v))
		} else {
			dst[start+i] = T(v)
		}
	}
	return dst, true
}

func AppendFixed64ArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	return AppendFixed64ArrBodyAs(dst, body, WireFixed64)
}

func AppendSfixed64ArrBody[T intOrUint](dst []T, body []byte) ([]T, bool) {
	return AppendFixed64ArrBodyAs(dst, body, WireSfixed64)
}

func AppendFixed64ArrBodyAs[T intOrUint](dst []T, body []byte, elem uint8) ([]T, bool) {
	if elem != WireFixed64 && elem != WireSfixed64 && elem != WireFloat64 {
		return nil, false
	}
	e, c, p, ok := ParseArrayHeader(body)
	if !ok || e != elem {
		return nil, false
	}
	dst, start := growSlice(dst, c)
	if c == 0 {
		return dst, true
	}
	if isLittleEndian && unsafe.Sizeof(T(0)) == 8 {
		out := unsafe.Slice((*byte)(unsafe.Pointer(&dst[start])), c*8)
		copy(out, body[p:p+c*8])
		return dst, true
	}
	for i := 0; i < c; i++ {
		v := binary.LittleEndian.Uint64(body[p:])
		p += 8
		if e == WireSfixed64 {
			dst[start+i] = T(int64(v))
		} else {
			dst[start+i] = T(v)
		}
	}
	return dst, true
}
func AppendFloat32ArrBody(dst []float32, body []byte) ([]float32, bool) {
	e, c, p, ok := ParseArrayHeader(body)
	if !ok || e != WireFloat32 {
		return nil, false
	}
	dst, start := growSlice(dst, c)
	if c == 0 {
		return dst, true
	}
	if isLittleEndian {
		out := unsafe.Slice((*byte)(unsafe.Pointer(&dst[start])), c*4)
		copy(out, body[p:p+c*4])
		return dst, true
	}
	for i := 0; i < c; i++ {
		dst[start+i] = math.Float32frombits(binary.LittleEndian.Uint32(body[p:]))
		p += 4
	}
	return dst, true
}
func AppendFloat64ArrBody(dst []float64, body []byte) ([]float64, bool) {
	e, c, p, ok := ParseArrayHeader(body)
	if !ok || e != WireFloat64 {
		return nil, false
	}
	dst, start := growSlice(dst, c)
	if c == 0 {
		return dst, true
	}
	if isLittleEndian {
		out := unsafe.Slice((*byte)(unsafe.Pointer(&dst[start])), c*8)
		copy(out, body[p:p+c*8])
		return dst, true
	}
	for i := 0; i < c; i++ {
		dst[start+i] = math.Float64frombits(binary.LittleEndian.Uint64(body[p:]))
		p += 8
	}
	return dst, true
}

func (e *Encoder) WriteStringArr(f uint16, v []string) {
	e.writeTag(f, WireArray)
	e.buf = EncodeStringArr(e.buf, v)
}
func (e *Encoder) WriteUint32Arr(f uint16, v []uint32) {
	e.writeTag(f, WireArray)
	e.buf = EncodeUintArr(e.buf, v)
}
func (e *Encoder) WriteSintArr(f uint16, v []int64) {
	e.writeTag(f, WireArray)
	e.buf = EncodeSintArr(e.buf, v)
}
func (e *Encoder) WriteFloat32Arr(f uint16, v []float32) {
	e.writeTag(f, WireArray)
	e.buf = EncodeFloat32Arr(e.buf, v)
}
func (e *Encoder) WriteFloat64Arr(f uint16, v []float64) {
	e.writeTag(f, WireArray)
	e.buf = EncodeFloat64Arr(e.buf, v)
}

// CountedArrLen returns the combined element count for arrays of elemType.
func CountedArrLen(packet []byte, field uint16, elemType uint8) int {
	total := 0
	for pos := 0; ; {
		body, next, match, valid := nextContainerField(packet, pos, field, WireArray, 2)
		if !valid {
			return 0
		}
		if !match {
			return total
		}
		pos = next
		e, c, p, ok := ParseArrayHeader(body)
		if !ok || e != elemType || !validateCountedArrBody(body, e, c, p) {
			return 0
		}
		total += c
	}
}

func validateCountedArrBody(body []byte, elem uint8, c, p int) bool {
	switch elem {
	case WireString:
		for range c {
			l, n := DecodeVarint(body[p:])
			if n == 0 || l > uint64(len(body)-p-n) {
				return false
			}
			p += n
			if !ValidUTF8(body[p : p+int(l)]) {
				return false
			}
			p += int(l)
		}
		return p == len(body)
	case WireBytes:
		for range c {
			l, n := DecodeVarint(body[p:])
			if n == 0 || l > uint64(len(body)-p-n) {
				return false
			}
			p += n + int(l)
		}
		return p == len(body)
	default:
		return validateArrayBodyWithDepth(body, p, elem, c, 1)
	}
}
func readArrays[T any](dst []T, packet []byte, field uint16, decode func([]T, []byte) ([]T, bool)) ([]T, bool) {
	orig := dst
	found := false
	for pos := 0; ; {
		body, next, match, valid := nextContainerField(packet, pos, field, WireArray, 2)
		if !valid {
			return orig, false
		}
		if !match {
			return dst, found
		}
		pos = next
		var ok bool
		dst, ok = decode(dst, body)
		if !ok {
			return orig, false
		}
		found = true
	}
}
func ReadStringArr(p []byte, f uint16) ([]string, bool) {
	return readArrays(nil, p, f, func(d []string, b []byte) ([]string, bool) { return AppendStringArrBody(d, b, false) })
}
func AppendStringArrZeroCopy(d []string, p []byte, f uint16) []string {
	d, _ = readArrays(d, p, f, func(d []string, b []byte) ([]string, bool) { return AppendStringArrBody(d, b, true) })
	return d
}
func ReadUint32Arr(p []byte, f uint16) ([]uint32, bool) {
	return readArrays(nil, p, f, AppendUintArrBody[uint32])
}
func AppendUint32Arr(d []uint32, p []byte, f uint16) []uint32 {
	d, _ = readArrays(d, p, f, AppendUintArrBody[uint32])
	return d
}
func ReadSintArr(p []byte, f uint16) ([]int64, bool) {
	return readArrays(nil, p, f, AppendSintArrBody[int64])
}
func ReadFloat32Arr(p []byte, f uint16) ([]float32, bool) {
	return readArrays(nil, p, f, AppendFloat32ArrBody)
}
func ReadFloat64Arr(p []byte, f uint16) ([]float64, bool) {
	return readArrays(nil, p, f, AppendFloat64ArrBody)
}
func AppendBytesArr(d [][]byte, p []byte, f uint16, zeroCopy bool) [][]byte {
	d, _ = readArrays(d, p, f, func(d [][]byte, b []byte) ([][]byte, bool) { return AppendBytesArrBody(d, b, zeroCopy) })
	return d
}
func AppendBoolArr(d []bool, p []byte, f uint16) []bool {
	d, _ = readArrays(d, p, f, AppendBoolArrBody)
	return d
}
func AppendUint64Arr(d []uint64, p []byte, f uint16) []uint64 {
	d, _ = readArrays(d, p, f, AppendUintArrBody[uint64])
	return d
}
func AppendSint32Arr(d []int32, p []byte, f uint16) []int32 {
	d, _ = readArrays(d, p, f, AppendSintArrBody[int32])
	return d
}
func AppendSint64Arr(d []int64, p []byte, f uint16) []int64 {
	d, _ = readArrays(d, p, f, AppendSintArrBody[int64])
	return d
}
func AppendFixed32Arr(d []uint32, p []byte, f uint16) []uint32 {
	d, _ = readArrays(d, p, f, AppendFixed32ArrBody[uint32])
	return d
}
func AppendFixed64Arr(d []uint64, p []byte, f uint16) []uint64 {
	d, _ = readArrays(d, p, f, AppendFixed64ArrBody[uint64])
	return d
}
func AppendSfixed32Arr(d []int32, p []byte, f uint16) []int32 {
	d, _ = readArrays(d, p, f, AppendSfixed32ArrBody[int32])
	return d
}
func AppendSfixed64Arr(d []int64, p []byte, f uint16) []int64 {
	d, _ = readArrays(d, p, f, AppendSfixed64ArrBody[int64])
	return d
}
func AppendFloat32Arr(d []float32, p []byte, f uint16) []float32 {
	d, _ = readArrays(d, p, f, AppendFloat32ArrBody)
	return d
}
func AppendFloat64Arr(d []float64, p []byte, f uint16) []float64 {
	d, _ = readArrays(d, p, f, AppendFloat64ArrBody)
	return d
}
