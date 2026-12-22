package pager

import (
	"bytes"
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

// TestWriteReadRoundTrip (T-PAGER-01) checks that a page written, then read
// back after Close and reopen, has identical bytes, and that a buffer of the
// wrong size is rejected with ErrBufferSize.
func TestWriteReadRoundTrip(t *testing.T) {
	const pageSize = 4096
	path := filepath.Join(t.TempDir(), "temp.db")
	p, err := Open(path, Options{PageSize: pageSize})
	if err != nil {
		t.Fatalf("open: want error = nil, got %v", err)
	}

	// A new file holds only the meta page.
	if p.NumPages() != 1 {
		p.Close()
		t.Fatalf("new file: want NumPages = 1, got %d", p.NumPages())
	}

	// A pattern that is not all zeros and not periodic at small offsets,
	// so an off-by-one offset or a skipped write cannot still compare equal.
	buf := make([]byte, pageSize)
	for i := range buf {
		buf[i] = byte(i * 7)
	}
	if err := p.WritePage(0, buf); err != nil {
		p.Close()
		t.Fatalf("WritePage(0): %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Reopen: the bytes must come from the file, not from memory.
	p2, err := Open(path, Options{PageSize: pageSize})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer p2.Close()

	got := make([]byte, pageSize)
	if err := p2.ReadPage(0, got); err != nil {
		t.Fatalf("ReadPage(0): %v", err)
	}
	if !bytes.Equal(got, buf) {
		t.Errorf("round trip: bytes differ (first byte want %d, got %d)", buf[1], got[1])
	}

	// Wrong buffer sizes are rejected, both for reads and writes.
	if err := p2.ReadPage(0, make([]byte, pageSize-1)); !errors.Is(err, ErrBufferSize) {
		t.Errorf("ReadPage with %d-byte buffer: want ErrBufferSize, got %v", pageSize-1, err)
	}
	if err := p2.WritePage(0, make([]byte, pageSize+1)); !errors.Is(err, ErrBufferSize) {
		t.Errorf("WritePage with %d-byte buffer: want ErrBufferSize, got %v", pageSize+1, err)
	}
}

// TestOutOfRange (T-PAGER-07) checks that reading or writing a page id at or
// past NumPages returns ErrPageOutOfRange instead of growing the file.
func TestOutOfRange(t *testing.T) {
	const pageSize = 4096
	path := filepath.Join(t.TempDir(), "test.db")
	p, err := Open(path, Options{PageSize: pageSize})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer p.Close()

	buf := make([]byte, pageSize)
	n := PageID(p.NumPages()) // first id that does NOT exist

	if err := p.ReadPage(n, buf); !errors.Is(err, ErrPageOutOfRange) {
		t.Errorf("ReadPage(%d) with NumPages=%d: want ErrPageOutOfRange, got %v", n, n, err)
	}
	if err := p.WritePage(n+5, buf); !errors.Is(err, ErrPageOutOfRange) {
		t.Errorf("WritePage(%d) with NumPages=%d: want ErrPageOutOfRange, got %v", n+5, n, err)
	}

	// The failed write must not have grown the file.
	if got := p.FileBytes(); got != pageSize {
		t.Errorf("after rejected write: want FileBytes = %d, got %d", pageSize, got)
	}
}

// TestIOCounters (T-PAGER-06) checks that IOStats counts exactly one read per
// ReadPage, one write per WritePage and one sync per Sync, with byte totals
// of PageSize each, and that failed calls are not counted.
func TestIOCounters(t *testing.T) {
	const pageSize = 4096
	path := filepath.Join(t.TempDir(), "test.db")
	p, err := Open(path, Options{PageSize: pageSize})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer p.Close()

	// Open itself must not count: the counters measure the workload only.
	if s := p.IOStats(); s != (IOStats{}) {
		t.Fatalf("after Open: want zero IOStats, got %+v", s)
	}

	buf := make([]byte, pageSize)
	const k, m = 3, 2
	for i := 0; i < m; i++ {
		if err := p.WritePage(0, buf); err != nil {
			t.Fatalf("WritePage: %v", err)
		}
	}
	for i := 0; i < k; i++ {
		if err := p.ReadPage(0, buf); err != nil {
			t.Fatalf("ReadPage: %v", err)
		}
	}
	if err := p.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	// Failed calls (out of range, bad buffer) must not be counted.
	_ = p.ReadPage(99, buf)
	_ = p.WritePage(0, buf[:10])

	want := IOStats{
		Reads:        k,
		Writes:       m,
		Syncs:        1,
		BytesRead:    k * pageSize,
		BytesWritten: m * pageSize,
	}
	if got := p.IOStats(); got != want {
		t.Errorf("IOStats:\n want %+v\n  got %+v", want, got)
	}
}
