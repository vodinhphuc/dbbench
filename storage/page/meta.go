package page

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
)

// ErrChecksum is returned by VerifyChecksum when a page's stored CRC32C
// does not match its contents: a torn write, a bit flip, or a page that was
// never written by this program.
var ErrChecksum = errors.New("page: checksum mismatch")

// ErrBadMeta is returned when page 0 is not a valid meta page for this
// program (wrong magic or format version), or when it describes a file
// created with a different configuration.
var ErrBadMeta = errors.New("page: bad meta page")

// EngineBTree identifies the B-tree engine in the meta page (SPEC §5.2).
const EngineBTree = 1

// FormatVersion is the on-disk format version written in every meta page.
const FormatVersion = 1

const offChecksum = 32

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// pageCRC computes CRC32C over the whole page with the checksum field
// (bytes 32..35) treated as zero, without modifying buf.
func pageCRC(buf []byte) uint32 {
	var zero [4]byte
	c := crc32.Update(0, castagnoli, buf[:offChecksum])
	c = crc32.Update(c, castagnoli, zero[:])
	return crc32.Update(c, castagnoli, buf[offChecksum+4:])
}

// SetChecksum stores the page's CRC32C at bytes 32..35. Call it last,
// after every other byte of the page is final (the buffer pool does this
// just before writing a page to disk).
func SetChecksum(buf []byte) {
	binary.LittleEndian.PutUint32(buf[offChecksum:], pageCRC(buf))
}

// VerifyChecksum returns ErrChecksum if the stored CRC32C does not match.
func VerifyChecksum(buf []byte) error {
	if binary.LittleEndian.Uint32(buf[offChecksum:]) != pageCRC(buf) {
		return ErrChecksum
	}
	return nil
}

// Meta is the content of page 0: what the file is and where the tree starts.
type Meta struct {
	Engine        uint8
	PageSize      uint32
	KeySize       uint16
	ValueSize     uint16
	RootPage      uint64   // page id of the root node
	Height        uint32   // levels L (root = level 1)
	RecordCount   uint64   // number of keys in the tree
	FreelistHead  uint64   // first free page, 0 = none
	FreelistCount uint64   // pages in the free list
	OptionsHash   [32]byte // SHA-256 of the tree options the file was built with
}

// EncodeMeta formats buf as the meta page (type 1, page id 0) holding m,
// at the SPEC §5.2 offsets, and sets its checksum.
func EncodeMeta(buf []byte, m Meta) {
	Init(buf, TypeMeta, 0, 0)
	le := binary.LittleEndian
	copy(buf[40:44], "BTDB")
	le.PutUint16(buf[44:], FormatVersion)
	buf[46] = m.Engine
	le.PutUint32(buf[48:], m.PageSize)
	le.PutUint16(buf[52:], m.KeySize)
	le.PutUint16(buf[54:], m.ValueSize)
	le.PutUint64(buf[56:], m.RootPage)
	le.PutUint32(buf[64:], m.Height)
	le.PutUint64(buf[72:], m.RecordCount)
	le.PutUint64(buf[80:], m.FreelistHead)
	le.PutUint64(buf[88:], m.FreelistCount)
	copy(buf[96:128], m.OptionsHash[:])
	SetChecksum(buf)
}

// DecodeMeta reads the meta page. It returns ErrChecksum (wrapped) if the
// page is damaged and ErrBadMeta if the magic or format version is wrong.
func DecodeMeta(buf []byte) (Meta, error) {
	if err := VerifyChecksum(buf); err != nil {
		return Meta{}, fmt.Errorf("meta page: %w", err)
	}
	if string(buf[40:44]) != "BTDB" || Type(buf) != TypeMeta {
		return Meta{}, fmt.Errorf("%w: magic %q", ErrBadMeta, buf[40:44])
	}
	le := binary.LittleEndian
	if v := le.Uint16(buf[44:]); v != FormatVersion {
		return Meta{}, fmt.Errorf("%w: format version %d, want %d", ErrBadMeta, v, FormatVersion)
	}
	m := Meta{
		Engine:        buf[46],
		PageSize:      le.Uint32(buf[48:]),
		KeySize:       le.Uint16(buf[52:]),
		ValueSize:     le.Uint16(buf[54:]),
		RootPage:      le.Uint64(buf[56:]),
		Height:        le.Uint32(buf[64:]),
		RecordCount:   le.Uint64(buf[72:]),
		FreelistHead:  le.Uint64(buf[80:]),
		FreelistCount: le.Uint64(buf[88:]),
	}
	copy(m.OptionsHash[:], buf[96:128])
	return m, nil
}
