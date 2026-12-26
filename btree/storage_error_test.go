package btree

import "testing"

// TestStorageErrorIsReturned: when the disk fails in the middle of an
// operation, Get/Put/Delete return the error and leave no page pinned.
func TestStorageErrorIsReturned(t *testing.T) {
	for _, o := range allOptions() {
		o.MaxKeys = 3
		tr := openTree(t, Options{KeySize: 16, ValueSize: 8, PoolFrames: 8, Tree: o})
		for i := uint64(0); i < 500; i++ {
			if err := tr.Put(intKey(i*2, 16), make([]byte, 8)); err != nil {
				t.Fatal(err)
			}
		}
		tr.pg.Close() // from now on every read and write fails
		failed := [3]int{}
		for i := uint64(0); i < 60; i++ {
			k := intKey(i*17%1000, 16)
			_, _, e0 := tr.Get(k)
			_, e1 := tr.Delete(k)
			e2 := tr.Put(k, make([]byte, 8))
			for j, err := range []error{e0, e1, e2} {
				if err != nil {
					failed[j]++
				}
			}
			if n := tr.bp.PinnedFrames(); n != 0 || len(tr.held) != 0 {
				t.Fatalf("%v: %d frames still pinned, %d held", o, n, len(tr.held))
			}
		}
		if failed[0] == 0 || failed[1] == 0 || failed[2] == 0 {
			t.Fatalf("%v: errors seen (get, delete, put) = %v, want all > 0", o, failed)
		}
	}
}
