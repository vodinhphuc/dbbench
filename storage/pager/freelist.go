package pager

import (
	"encoding/binary"
	"errors"
)

// ErrFreeMeta is returned by Free(0): page 0 is the meta page and is never freed.
var ErrFreeMeta = errors.New("pager: cannot free the meta page")

// pageTypeFreelist marks a page that sits in the free list (SPEC §5.2 page_type).
const pageTypeFreelist = 10

// Alloc returns a page id for a new page. It reuses the most recently freed
// page if there is one (costing one page read to learn the next free id),
// otherwise it grows the file by one zero-filled page. It never returns 0.
func (p *Pager) Alloc() (PageID, error) {
	// p.freeHead == 0 (meta page) ~ no free head
	if p.freeHeadID != 0 {
		//find where is next free page to assign as head
		// (pop head of free pages stack)
		freeHeadPageBytes := make([]byte, p.pageSize)
		err := p.ReadPage(p.freeHeadID, freeHeadPageBytes)
		if err != nil {
			return 0, err
		}
		freeHeadID := p.freeHeadID
		// nextFreeHeadID right node id encoded in 8 bytes in header: 16:24
		// decoded from buffer of head free page
		nextFreeHeadID := PageID(binary.LittleEndian.Uint64(freeHeadPageBytes[16:24]))

		p.freeHeadID = nextFreeHeadID
		p.freeCount--

		return freeHeadID, nil
	}

	// grows the file: change file's size =  add one page's size
	err := p.file.Truncate(int64(p.numPages+1) * int64(p.pageSize))
	if err != nil {
		return 0, err
	}

	id := PageID(p.numPages)
	p.numPages++

	return id, nil
}

// Free puts page id on the free list. The page is overwritten with the
// free-page format: page_type 10 at byte 0, next free id at bytes 16..23.
// It returns ErrFreeMeta for page 0 and ErrPageOutOfRange for id >= NumPages.
func (p *Pager) Free(id PageID) error {
	if id == 0 {
		return ErrFreeMeta
	}
	if id >= PageID(p.numPages) {
		return ErrPageOutOfRange
	}

	// create free page to overwrite to disk
	buf := make([]byte, p.pageSize)
	buf[0] = pageTypeFreelist
	// Put to free list
	binary.LittleEndian.PutUint64(buf[16:24], uint64(p.freeHeadID))
	err := p.WritePage(id, buf)
	if err != nil {
		return err
	}

	p.freeHeadID = id
	p.freeCount++

	return nil
}

// FreeList returns the free list's head page (0 = empty) and its length,
// for the index to save in the meta page.
func (p *Pager) FreeList() (head PageID, count uint64) {
	return p.freeHeadID, p.freeCount
}

// RestoreFreeList sets the free list after Open from values the index
// saved in the meta page. The chain itself is already on disk.
func (p *Pager) RestoreFreeList(head PageID, count uint64) {
	p.freeHeadID = head
	p.freeCount = count
}
