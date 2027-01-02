//go:build unix

package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"runtime/coverage"
	"syscall"
)

const (
	covEdgeBytes  = 65536
	covBlockBytes = 65536
	covTotalBytes = covEdgeBytes + covBlockBytes + 4 // 131076
)

var (
	covShm         []byte
	covBuf         bytes.Buffer
	covSeenFuncs   map[uint64]uint32
	covTotalGuards uint32
)

// initCovShm mmaps the CRUCIBLE_COV_SHM shared-memory file if the env var is set.
func initCovShm() {
	path := os.Getenv("CRUCIBLE_COV_SHM")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	data, err := syscall.Mmap(int(f.Fd()), 0, covTotalBytes, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return
	}
	covShm = data
	// Clear any startup/init counters so the first request reports only request coverage.
	_ = coverage.ClearCounters()
}

// flushCovShm snapshots Go runtime coverage counters into CRUCIBLE_COV_SHM and resets them.
func flushCovShm() {
	if covShm == nil {
		return
	}
	covBuf.Reset()
	if err := coverage.WriteCounters(&covBuf); err != nil {
		return
	}
	parseAndWriteCounters(covBuf.Bytes(), covShm)
	_ = coverage.ClearCounters()
}

// parseAndWriteCounters parses Go's internal/coverage counter file format
// (header + segments of function counter arrays) and updates the 131076-byte
// CRUCIBLE_COV_SHM bitmap.
func parseAndWriteCounters(b []byte, shm []byte) {
	// CounterFileHeader is 32 bytes:
	// [0..4]   Magic: "\x00cwm"
	// [4..8]   Version (uint32 LE)
	// [8..24]  MetaHash ([16]byte)
	// [24]     CFlavor (uint8)
	// [25]     BigEndian (bool)
	// [26..32] padding
	const headerSize = 32
	const footerSize = 16
	if len(b) < headerSize+footerSize {
		return
	}
	if b[0] != 0x00 || b[1] != 'c' || b[2] != 'w' || b[3] != 'm' {
		return
	}
	cFlavor := b[24] // 1 = CtrRaw, 2 = CtrULeb128
	var bo binary.ByteOrder = binary.LittleEndian
	if b[25] != 0 {
		bo = binary.BigEndian
	}

	pos := headerSize
	end := len(b) - footerSize

	readU32 := func() (uint32, bool) {
		if cFlavor == 2 { // CtrULeb128
			var val uint32
			var shift uint
			for pos < end {
				c := b[pos]
				pos++
				val |= uint32(c&0x7f) << shift
				if c&0x80 == 0 {
					return val, true
				}
				shift += 7
				if shift >= 35 {
					return 0, false
				}
			}
			return 0, false
		}
		if pos+4 > end {
			return 0, false
		}
		v := bo.Uint32(b[pos : pos+4])
		pos += 4
		return v, true
	}

	// Parse one or more CounterSegments.
	for pos+16 <= end {
		// CounterSegmentHeader: FcnEntries (uint64), StrTabLen (uint32), ArgsLen (uint32)
		fcnEntries := bo.Uint64(b[pos : pos+8])
		strTabLen := bo.Uint32(b[pos+8 : pos+12])
		argsLen := bo.Uint32(b[pos+12 : pos+16])
		pos += 16

		// Skip string table + args table, padded to 4-byte boundary.
		pos += int((strTabLen + argsLen + 3) &^ 3)
		if pos > end {
			break
		}

		// Each function entry: numCounters, pkgID, funcID, counters[numCounters].
		for i := uint64(0); i < fcnEntries; i++ {
			numCounters, ok := readU32()
			if !ok {
				pos = end
				break
			}
			pkgID, ok := readU32()
			if !ok {
				pos = end
				break
			}
			funcID, ok := readU32()
			if !ok {
				pos = end
				break
			}
			if covSeenFuncs == nil {
				covSeenFuncs = make(map[uint64]uint32, 256)
			}
			fnKey := uint64(pkgID)<<32 | uint64(funcID)
			if _, seen := covSeenFuncs[fnKey]; !seen {
				covSeenFuncs[fnKey] = numCounters
				covTotalGuards += numCounters
			}
			for c := uint32(0); c < numCounters; c++ {
				count, ok := readU32()
				if !ok {
					pos = end
					break
				}
				if count > 0 {
					// Stable hash of (pkgID, funcID, counterIndex) into [0, 65536).
					h := pkgID*2654435761 ^ funcID*2246822519 ^ c*3266489917
					h ^= h >> 16
					slot := h & (covEdgeBytes - 1)
					v := uint32(shm[slot]) + count
					if v > 255 {
						v = 255
					}
					shm[slot] = byte(v)
					shm[covEdgeBytes+slot] = 1
				}
			}
		}
		// Pad end of segment to 4-byte boundary.
		pos = (pos + 3) &^ 3
	}

	binary.LittleEndian.PutUint32(shm[covEdgeBytes+covBlockBytes:covTotalBytes], covTotalGuards)
}
