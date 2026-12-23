package page

import "encoding/binary"

// Cell returns cell i (in slot order) as a slice into buf, not a copy.
// The caller must ensure 0 <= i < CellCount.
func Cell(buf []byte, i int) []byte {
	//The slot array starts at byte 40 and each slot is 2 bytes, so slot i is at HeaderSize + 2*i.
	slotIdx := HeaderSize + 2*i
	off := int(binary.LittleEndian.Uint16(buf[slotIdx:]))

	//cell occupies buf[off : off+CellSize(buf)]
	return buf[off : off+CellSize(buf)]
}

// InsertCell inserts cell at slot position i (0 <= i <= CellCount),
// shifting slots i..n-1 one place right. The cell bytes are written at
// the low end of the cell area. It returns ErrCellSize, ErrSlotIndex or
// ErrPageFull without changing the page.
func InsertCell(buf []byte, i int, cell []byte) error {
	// wrong len(cell)
	cellSize := CellSize(buf)
	cellCount := CellCount(buf)
	if len(cell) != cellSize {
		return ErrCellSize
	}
	// i < 0 or i > CellCount
	if i < 0 || i > cellCount {
		return ErrSlotIndex
	}
	// cell + slot do not fit
	if len(cell)+2 > FreeSpace(buf) {
		return ErrPageFull
	}

	// Enough space in total, but not as one contiguous gap: compact first.
	if gap := int(binary.LittleEndian.Uint16(buf[6:])) - int(binary.LittleEndian.Uint16(buf[4:])); gap < cellSize+2 {
		Compact(buf)
	}

	// shifting slots i..n-1 one place right :   // where slot(k) = HeaderSize + 2*k
	slot := HeaderSize + 2*i
	endSlot := HeaderSize + 2*cellCount

	nextSlot := HeaderSize + 2*(i+1)
	nextEndSlot := HeaderSize + 2*(cellCount+1)

	copy(buf[nextSlot:nextEndSlot], buf[slot:endSlot])

	// write cell to free slot
	freeEnd := int(binary.LittleEndian.Uint16(buf[6:8]))
	freeStart := int(binary.LittleEndian.Uint16(buf[4:6]))
	newEnd := freeEnd - cellSize
	// write data to Cell
	copy(buf[newEnd:], cell)

	// Update headers
	// slot i -> point to new inserted cell
	binary.LittleEndian.PutUint16(buf[slot:], uint16(newEnd))
	// free start @4:6 = slots + 2
	binary.LittleEndian.PutUint16(buf[4:], uint16(freeStart+2))
	// free end @6:8 = free_end - CellSize
	binary.LittleEndian.PutUint16(buf[6:], uint16(newEnd))
	// Cell Count @2:4
	binary.LittleEndian.PutUint16(buf[2:4], uint16(cellCount+1))

	return nil
}

// DeleteCell removes slot i (0 <= i < CellCount), shifting slots i+1..n-1
// one place left. The cell's bytes stay where they are as a hole, counted
// in frag_bytes (@36) until the next Compact.
func DeleteCell(buf []byte, i int) {
	// shifting slots i+1..n-1 one place left
	slotIndx := HeaderSize + 2*i
	cellCount := CellCount(buf)
	nextSlotIndx := slotIndx + 2
	lastSlot := HeaderSize + 2*cellCount
	newLastSlot := lastSlot - 2
	copy(buf[slotIndx:newLastSlot], buf[nextSlotIndx:lastSlot])

	// update meta
	// cell count -1
	binary.LittleEndian.PutUint16(buf[2:], uint16(cellCount-1))

	// free start - 2 (=slot array's size)
	freeStart := int(binary.LittleEndian.Uint16(buf[4:]))
	binary.LittleEndian.PutUint16(buf[4:], uint16(freeStart-2))
	// fragment: the cell's bytes become a hole of CellSize bytes
	fragment := int(binary.LittleEndian.Uint16(buf[36:]))
	binary.LittleEndian.PutUint16(buf[36:], uint16(fragment+CellSize(buf)))
}

// Compact moves all cells together at the end of the page so the free
// space is one contiguous gap. Slot order and cell contents are unchanged;
// frag_bytes becomes 0.
func Compact(buf []byte) {
	n, cs := CellCount(buf), CellSize(buf)
	// Copy every cell out first: moving one cell in place could overwrite
	// another that has not been moved yet.
	tmp := make([]byte, n*cs)
	for k := 0; k < n; k++ {
		copy(tmp[k*cs:], Cell(buf, k))
	}
	// Rewrite them tightly from the end of the page, in slot order.
	end := len(buf)
	for k := 0; k < n; k++ {
		end -= cs
		copy(buf[end:], tmp[k*cs:(k+1)*cs])
		binary.LittleEndian.PutUint16(buf[HeaderSize+2*k:], uint16(end))
	}
	clear(buf[HeaderSize+2*n : end]) // the gap is zero again (tidy hex dumps)
	binary.LittleEndian.PutUint16(buf[6:], uint16(end))
	binary.LittleEndian.PutUint16(buf[36:], 0)
}
