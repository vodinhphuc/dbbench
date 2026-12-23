//	Page :
//
// byte 0            40                 free_start      free_end                4096
//
//	[ header 40B | slot0 slot1 slot2 → |    free gap     | ← cellC cellA cellB ]
//	               (2B offsets, kept      (both ends    l       (cells in arrival order,
//	                in KEY order)          grow toward        grow down from the end)
//	                                       each other)
//
// Package page encodes the on-disk page layout: a 40-byte
// HEADER, a slot array growing up, and fixed-size cells growing down.
//
//	byte  0                40          102                       252                                  4096
//	      ┌────────────────┬───────────┬─────────────────────────┬────────────────────────────────────┐
//	      │ HEADER 40 B    │ SLOT ARRAY│      FREE SPACE         │            CELL AREA                │
//	      │ type=2 (btree) │ 31 × 2 B  │        150 B            │  31 cell × 124 B = 3 844 B          │
//	      │ flags=0        │ ──────▶   │                         │                          ◀──────   │
//	      │ cell_count=31  │ (tăng dần │                         │ (cell mới chèn ở đầu vùng cell)     │
//	      │ free_start=102 │  theo     │                         │                                     │
//	      │ free_end=252   │  khóa)    │                         │                                     │
//	      │ page_id=57     │           │                         │                                     │
//	      │ aux1 = con phải│           │                         │                                     │
//	      │ checksum CRC32C│           │                         │                                     │
//	      └────────────────┴───────────┴─────────────────────────┴────────────────────────────────────┘
//
//	slot[i] = offset (u16) của cell thứ i theo thứ tự khóa      ví dụ slot[0] = 3972 → cell tại byte 3972..4095
//
//	một cell (B-tree):   ┌──────────────┬────────────────────┬──────────────────────────────┐
//	                     │ child  u64   │ key    16 B         │ value      100 B             │
//	                     │ (0 nếu là lá)│ big-endian          │                              │
//	                     └──────────────┴────────────────────┴──────────────────────────────┘
package page

import (
	"encoding/binary"
	"errors"
)

// HeaderSize is the size of the common page header in bytes.
const HeaderSize = 40

// Page types, stored at byte 0.
const (
	TypeFree        uint8 = iota // 0
	TypeMeta                     // 1
	TypeBTreeNode                // 2
	TypeBPTInternal              // 3
	TypeBPTLeaf                  // 4
	TypeHashDir                  // 5
	TypeHashBucket               // 6
	TypeSSTData                  // 7
	TypeSSTIndex                 // 8
	TypeSSTBloom                 // 9
	TypeFreelist                 // 10
	TypeOverflow                 // 11
)

var (
	ErrPageFull  = errors.New("page: not enough free space")    // InsertCell: cell + slot do not fit
	ErrCellSize  = errors.New("page: cell length != cell size") // InsertCell: wrong len(cell)
	ErrSlotIndex = errors.New("page: slot index out of range")  // InsertCell: i < 0 or i > CellCount
)

// Init formats buf as an empty page of type typ with the given page id and
// fixed cell size. It zeroes the whole buffer first.
func Init(buf []byte, typ uint8, id uint64, cellSize int) {
	// all to 0
	clear(buf)
	// page_type
	buf[0] = typ
	// free_start
	binary.LittleEndian.PutUint16(buf[4:6], HeaderSize)
	// free_end
	binary.LittleEndian.PutUint16(buf[6:8], uint16((len(buf))))
	// page_id
	binary.LittleEndian.PutUint64(buf[8:16], id)
	// cell_size
	binary.LittleEndian.PutUint16(buf[38:40], uint16(cellSize))
}

// Header getters/setters, one line each:
// Type, IsLeaf/SetLeaf (bit 0 of flags @1), CellCount (@2), ID (@8),
// Aux1/SetAux1 (@16), Aux2/SetAux2 (@24), CellSize (@38).
// Type returns the page type stored at byte 0.
func Type(buf []byte) uint8 { return uint8(buf[0]) }

// IsLeaf reports whether bit 0 of flags (byte 1) is set.
func IsLeaf(buf []byte) bool { return buf[1]&1 == 1 }

// SetLeaf sets or clears bit 0 of flags, leaving the other bits unchanged.
func SetLeaf(buf []byte, leaf bool) {
	if leaf {
		buf[1] |= 1
	} else {
		buf[1] &^= 1
	}
}

// CellCount returns the number of cells (slots) in the page (u16 @2).
func CellCount(buf []byte) int { return int(binary.LittleEndian.Uint16(buf[2:])) }

// ID returns the page id stored in the header (u64 @8).
func ID(buf []byte) uint64 { return binary.LittleEndian.Uint64(buf[8:16]) }

// Aux1 returns aux1 (u64 @16): the rightmost child in a B-tree node.
func Aux1(buf []byte) uint64 { return binary.LittleEndian.Uint64(buf[16:24]) }

// SetAux1 sets aux1.
func SetAux1(buf []byte, v uint64) { binary.LittleEndian.PutUint64(buf[16:24], v) }

// Aux2 returns aux2 (u64 @24), reserved per structure.
func Aux2(buf []byte) uint64 { return binary.LittleEndian.Uint64(buf[24:32]) }

// SetAux2 sets aux2.
func SetAux2(buf []byte, v uint64) { binary.LittleEndian.PutUint64(buf[24:32], v) }

// CellSize returns the fixed cell size of this page (u16 @38).
func CellSize(buf []byte) int { return int(binary.LittleEndian.Uint16(buf[38:])) }

// FreeSpace returns the bytes available for new cells and slots:
// the contiguous gap (free_end − free_start) plus the holes left by
// deletes (frag_bytes @36).
// FreeSpace = free_end(@6) − free_start(@4) + frag_bytes(@36)
func FreeSpace(buf []byte) int {
	freeEnd := binary.LittleEndian.Uint16(buf[6:])
	freeStart := binary.LittleEndian.Uint16(buf[4:])
	fragBytes := binary.LittleEndian.Uint16(buf[36:])
	return int(freeEnd) - int(freeStart) + int(fragBytes)
}
