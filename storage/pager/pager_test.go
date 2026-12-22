package pager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRejectsBadPageSize(t *testing.T) {
	cases := []struct {
		name     string
		pageSize int
	}{
		{name: "zero", pageSize: 0},            // zero => Every page overwrite meta page
		{name: "negative", pageSize: -4096},    // negative => negative file offsets
		{name: "unaligned", pageSize: 4097},    // not a multiple of 4096: read-modify-write, the counters lie
		{name: "too_small", pageSize: 1024},    // several pages share one fs block
		{name: "not_allowed", pageSize: 12288}, // aligned, but outside the spec's {4096, 8192, 16384}
		{name: "too_large", pageSize: 32768},   // outside the spec, with huge write amplification
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			p, err := Open(path, Options{PageSize: tc.pageSize})
			if !errors.Is(err, ErrInvalidPageSize) {
				if p != nil {
					p.Close()
				}
				t.Errorf("page size %d: want ErrInvalidPageSize, got %v", tc.pageSize, err)
			}
		})
	}
}

func TestOpenAcceptsValidPageSize(t *testing.T) {
	for _, size := range []int{4096, 8192, 16384} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			p, err := Open(path, Options{PageSize: size})
			if !errors.Is(err, nil) {
				t.Fatalf("page size %d: want to error is nil, got %v", size, err)
			}
			if p.pageSize != size {
				t.Errorf("page size %d: want to page.PageSize is %d, got %v", size, size, p.PageSize())
			}

			if err := p.Close(); !errors.Is(err, nil) {
				t.Errorf("page size %d: want page.Close error = nil, got %v", size, err)
			}
		})
	}
}

func TestOpenRejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	const pageSize = 4096
	// A file of 5000 bytes: 1 full page of 4096 + a 904-byte partial page
	const fileSize = 5000
	if err := os.WriteFile(path, make([]byte, fileSize), 0o644); err != nil {
		t.Fatalf("setup: %v", err)
	}

	p, err := Open(path, Options{PageSize: pageSize})
	if !errors.Is(err, ErrCorruptFile) {
		if p != nil {
			p.Close()
		}
		t.Errorf("file of %d bytes, page size %d: want ErrCorruptFile, got %v", fileSize, pageSize, err)
	}
}

// TestOpenKeepsExistingPages checks that reopening a valid multi-page
// file keeps every page: Open must not truncate an existing database.
func TestOpenKeepsExistingPages(t *testing.T) {
	// create a file of 3 × 4096 bytes (os.WriteFile, like your corrupt test)
	path := filepath.Join(t.TempDir(), "test.db")
	const pageSize = 4096
	const numPages = 3
	const fileSize = numPages * pageSize
	if err := os.WriteFile(path, make([]byte, fileSize), 0o644); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// Open it with PageSize 4096, t.Fatalf on error, defer p.Close()
	p, err := Open(path, Options{PageSize: pageSize})
	if !errors.Is(err, nil) {
		t.Fatalf("file of %d bytes, page size %d: want err = nil, got %v", fileSize, pageSize, err)
	}
	defer p.Close()

	// assert p.numPages == 3
	if p.numPages != fileSize/pageSize {
		t.Errorf("file of %d bytes, page size %d: want numPages = %d, got %d", fileSize, pageSize, numPages, p.numPages)
	}
	//assert the file is still 12288 bytes (os.Stat(path) → Size())
	stat, err := os.Stat(path)
	if err != nil {
		t.Fatalf("file of %d bytes, page size %d: want stat error = nil, got %v", fileSize, pageSize, err)
	}

	if stat.Size() != fileSize {
		t.Errorf("file of %d bytes, page size %d: want stat.Size() = %d, got %d", fileSize, pageSize, fileSize, stat.Size())
	}
}
