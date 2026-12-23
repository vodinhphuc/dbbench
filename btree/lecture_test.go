package btree

import (
	"testing"
)

// The lecture's examples (Lecture 6 = CLRS 18.2–18.3), with t = 3 (a node
// holds 2..5 keys). Each step must produce exactly the tree on the slide.

var slide30 = [][]string{{"G M P X"}, {"A C D E", "J K", "N O", "R S T U V", "Y Z"}}

// TestInsertLectureExample (T-BT-02/06, slides 30–33).
func TestInsertLectureExample(t *testing.T) {
	tr := letterTree(t, 5, TreeOptions{})
	buildTree(t, tr, slide30)
	steps := []struct {
		key    string
		want   [][]string
		splits uint64
		height int
		what   string
	}{
		{"B", [][]string{{"G M P X"}, {"A B C D E", "J K", "N O", "R S T U V", "Y Z"}}, 0, 2,
			"leaf has room: no split"},
		{"Q", [][]string{{"G M P T X"}, {"A B C D E", "J K", "N O", "Q R S", "U V", "Y Z"}}, 1, 2,
			"full leaf R S T U V is split before descending: T goes up"},
		{"L", [][]string{{"P"}, {"G M", "T X"}, {"A B C D E", "J K L", "N O", "Q R S", "U V", "Y Z"}}, 2, 3,
			"the root is full: split it first, height 2 → 3"},
		{"F", [][]string{{"P"}, {"C G M", "T X"}, {"A B", "D E F", "J K L", "N O", "Q R S", "U V", "Y Z"}}, 3, 3,
			"full leaf A B C D E split: C goes up"},
	}
	for _, s := range steps {
		if err := tr.Put(letterKey(s.key), letterVal(s.key)); err != nil {
			t.Fatalf("Put(%s): %v", s.key, err)
		}
		if got := levels(t, tr); !sameLevels(got, s.want) {
			t.Fatalf("insert %s (%s):\n want %v\n  got %v", s.key, s.what, s.want, got)
		}
		st := tr.Stats()
		if st.Splits != s.splits || st.Height != s.height {
			t.Errorf("insert %s: splits=%d height=%d, want %d %d", s.key, st.Splits, st.Height, s.splits, s.height)
		}
		if err := tr.Check(); err != nil {
			t.Fatalf("insert %s: %v", s.key, err)
		}
	}
}

var afterInsert = [][]string{{"P"}, {"C G M", "T X"}, {"A B", "D E F", "J K L", "N O", "Q R S", "U V", "Y Z"}}

// TestDeleteLectureExample (T-BT-03a..e, slides 45–49): every case.
func TestDeleteLectureExample(t *testing.T) {
	tr := letterTree(t, 5, TreeOptions{})
	buildTree(t, tr, afterInsert)
	steps := []struct {
		key    string
		want   [][]string
		height int
		what   string
	}{
		{"F", [][]string{{"P"}, {"C G M", "T X"}, {"A B", "D E", "J K L", "N O", "Q R S", "U V", "Y Z"}}, 3,
			"case 1: key in a leaf"},
		{"M", [][]string{{"P"}, {"C G L", "T X"}, {"A B", "D E", "J K", "N O", "Q R S", "U V", "Y Z"}}, 3,
			"case 2a: predecessor L replaces M"},
		{"G", [][]string{{"P"}, {"C L", "T X"}, {"A B", "D E J K", "N O", "Q R S", "U V", "Y Z"}}, 3,
			"case 2c: D E + G + J K merged, then G removed"},
		{"D", [][]string{{"C L P T X"}, {"A B", "E J K", "N O", "Q R S", "U V", "Y Z"}}, 2,
			"case 3b: C L + P + T X merged, the root empties, height 3 → 2"},
		{"B", [][]string{{"E L P T X"}, {"A C", "J K", "N O", "Q R S", "U V", "Y Z"}}, 2,
			"case 3a: A B borrows C through the parent, E moves up"},
	}
	_, free0 := tr.pg.FreeList()
	for _, s := range steps {
		found, err := tr.Delete(letterKey(s.key))
		if err != nil || !found {
			t.Fatalf("Delete(%s): found=%v err=%v", s.key, found, err)
		}
		if got := levels(t, tr); !sameLevels(got, s.want) {
			t.Fatalf("delete %s (%s):\n want %v\n  got %v", s.key, s.what, s.want, got)
		}
		if tr.Stats().Height != s.height {
			t.Errorf("delete %s: height %d, want %d", s.key, tr.Stats().Height, s.height)
		}
		if err := tr.Check(); err != nil {
			t.Fatalf("delete %s: %v", s.key, err)
		}
	}
	// G merged one leaf away; D merged an internal node away and freed the old root.
	if _, free := tr.pg.FreeList(); free-free0 != 3 {
		t.Errorf("pages freed: %d, want 3 (merge, merge, old root)", free-free0)
	}
	st := tr.Stats()
	if st.Merges != 2 || st.Borrows != 1 {
		t.Errorf("merges=%d borrows=%d, want 2 1", st.Merges, st.Borrows)
	}
}

// TestDeleteSuccessorCase2b: the left child has t − 1 keys, the right has
// t, so the successor D replaces C.
func TestDeleteSuccessorCase2b(t *testing.T) {
	tr := letterTree(t, 5, TreeOptions{})
	buildTree(t, tr, [][]string{{"C L"}, {"A B", "D E F", "M N"}})
	if _, err := tr.Delete(letterKey("C")); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"D L"}, {"A B", "E F", "M N"}}
	if got := levels(t, tr); !sameLevels(got, want) {
		t.Fatalf("case 2b:\n want %v\n  got %v", want, got)
	}
}

// TestDeleteMissing: deleting an absent key changes nothing.
func TestDeleteMissing(t *testing.T) {
	tr := letterTree(t, 5, TreeOptions{})
	buildTree(t, tr, afterInsert)
	found, err := tr.Delete(letterKey("H"))
	if err != nil || found {
		t.Fatalf("Delete(H): found=%v err=%v", found, err)
	}
	if got := levels(t, tr); !sameLevels(got, afterInsert) {
		t.Errorf("tree changed by deleting a missing key:\n%v", got)
	}
}

// TestSearchStopsEarly (T-BT-01, slide 17): a key in the root costs one
// page access; a key one level down costs two.
func TestSearchStopsEarly(t *testing.T) {
	tr := letterTree(t, 5, TreeOptions{})
	buildTree(t, tr, slide30)
	for _, c := range []struct {
		key     string
		found   bool
		fetches uint64
	}{{"M", true, 1}, {"K", true, 2}, {"H", false, 2}} {
		before := tr.IO().Fetches
		_, found, err := tr.Get(letterKey(c.key))
		if err != nil || found != c.found {
			t.Fatalf("Get(%s): found=%v err=%v", c.key, found, err)
		}
		if d := tr.IO().Fetches - before; d != c.fetches {
			t.Errorf("Get(%s): %d page fetches, want %d", c.key, d, c.fetches)
		}
	}
}

// TestInsertSpecPageNumbers (SPEC §5.0 A6, t = 2): 10..60 into an empty
// tree gives exactly the page-numbered shapes in the spec.
func TestInsertSpecPageNumbers(t *testing.T) {
	tr := openTree(t, Options{KeySize: 16, ValueSize: 100, Tree: TreeOptions{MaxKeys: 3}})
	for _, k := range []uint64{10, 20, 30, 40, 50, 60} {
		if err := tr.Put(intKey(k, 16), make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := tr.Dump(true)
	want := "L1  p2[20 40]\nL2  p1[10] p3[30] p4[50 60]\n"
	if got != want {
		t.Errorf("SPEC A6 shapes:\n want %q\n  got %q", want, got)
	}
}

// TestBottomUpInsertSmall (T-BT-10): the same 10..60 with SplitOnOverflow.
// A node splits only when it really holds 2t = 4 keys; the left half keeps
// t = 2 keys and key t moves up.
func TestBottomUpInsertSmall(t *testing.T) {
	tr := openTree(t, Options{KeySize: 16, ValueSize: 100, Tree: TreeOptions{MaxKeys: 3, SplitTiming: SplitOnOverflow}})
	for _, k := range []uint64{10, 20, 30, 40, 50, 60} {
		if err := tr.Put(intKey(k, 16), make([]byte, 100)); err != nil {
			t.Fatal(err)
		}
		if err := tr.Check(); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := tr.Dump(true)
	// 40: [10 20 30 40] overflows → [10 20] 30 [40]; 60: [40 50 60] fits.
	want := "L1  p3[30]\nL2  p1[10 20] p2[40 50 60]\n"
	if got != want {
		t.Errorf("bottom-up shapes:\n want %q\n  got %q", want, got)
	}
	if tr.Stats().Splits != 1 {
		t.Errorf("splits = %d, want 1 (the one-pass version needs 2 here)", tr.Stats().Splits)
	}
}
