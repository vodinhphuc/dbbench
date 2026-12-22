// Package pager stores fixed-size pages in a single file (SPEC 5.1).
package pager

import (
	"errors"
	"os"
)

// ErrInvalidPageSize is returned by Open when Options.PageSize is not
// 4096, 8192 or 16384.
// ErrCorruptFile is returned by Open when the file's length is not a
// whole number of pages (a torn write, or the wrong page size).
var (
	ErrInvalidPageSize = errors.New("pager: invalid pages size")
	ErrCorruptFile     = errors.New("pager: file size is not a multiple of the page size")
)

// PageID numbers a page. Page id lives at byte offset id × PageSize.
// Page 0 is the meta page.
type PageID uint64

// Options configures Open.
// PageSize: bytes per page; must be 4096, 8192 or 16384.
type Options struct {
	PageSize int
}

// Pager reads and writes fixed-size pages of a single database file.
// Page id lives at byte offset id × pageSize; page 0 is the meta page.
// The page size is fixed when the file is opened and never changes.
// A Pager is not safe for concurrent use.
type Pager struct {
	file     *os.File // the open database file (read-write)
	pageSize int      // bytes per page: 4096, 8192 or 16384
	numPages uint64   // pages in the file, always file size / pageSize; ≥ 1 after Open
}

// Open opens the database file at path, creating it if it does not exist.
// A new file is sized to exactly one page (the meta page, page 0).
// An existing file must be a whole number of pages.
// It returns ErrInvalidPageSize before touching the disk if
// opts.PageSize is not allowed, and ErrCorruptFile if the file's
// length is not a multiple of the page size.
func Open(path string, opts Options) (*Pager, error) {
	// Check page size option
	switch opts.PageSize {
	case 4096, 8192, 16384:
	default:
		return nil, ErrInvalidPageSize
	}

	//Open or create file
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}

	// Check current file size -> State of index file
	stats, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	fileSize := stats.Size()

	// New file -> create new one and return
	if fileSize == 0 {
		err := f.Truncate(int64(opts.PageSize))
		if err != nil {
			f.Close()
			return nil, err
		}

		// how to create meta page for now?

		return &Pager{
			file:     f,
			pageSize: opts.PageSize,
			numPages: 1, // meta page in page 0
		}, nil
	}

	// Existed file but wrong file size
	// Exp: saved in 8194 bytes/slot, but open with 4096 bytes
	if fileSize%int64(opts.PageSize) != 0 {
		f.Close()
		return nil, ErrCorruptFile
	}

	// Existed index file with data => calculate file size
	return &Pager{
		file:     f,
		pageSize: opts.PageSize,
		numPages: uint64(fileSize / int64(opts.PageSize)),
	}, nil
}

// PageSize returns the page size, in bytes, the pager was opened with.
func (p *Pager) PageSize() int { return p.pageSize }

// Close closes the underlying file. It returns any error the OS reports,
// including delayed write errors. The Pager must not be used afterwards.
func (p *Pager) Close() error { return p.file.Close() }
