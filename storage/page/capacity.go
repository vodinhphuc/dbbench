package page

// BTreeMaxKeys is K, the most keys a B-tree node page can hold (SPEC §5.5):
// each key costs key + value + 8 (its left child pointer) + 2 (its slot);
// the rightmost child lives in the header's aux1, so it costs nothing extra.
//
//	K = ⌊(P − 40) / (k + v + 10)⌋      4096, 16, 100 → ⌊4056/126⌋ = 32
func BTreeMaxKeys(pageSize, keySize, valueSize int) int {
	return (pageSize - HeaderSize) / (keySize + valueSize + 8 + 2)
}

// MinDegree is the lecture's t for a node that can hold maxKeys keys:
// t = ⌊(K + 1) / 2⌋, so a full node has 2t − 1 ≤ K keys and every non-root
// node keeps at least t − 1.
func MinDegree(maxKeys int) int { return (maxKeys + 1) / 2 }

// BPlusInternalMaxKeys: an internal B+tree node stores key + child + slot
// only (no values), so it holds many more keys: 4096, 16 → 156 (fanout 157).
func BPlusInternalMaxKeys(pageSize, keySize int) int {
	return (pageSize - HeaderSize) / (keySize + 8 + 2)
}

// BPlusLeafMaxKeys: a B+tree leaf stores key + value + slot; the next-leaf
// pointer lives in aux1. 4096, 16, 100 → 34.
func BPlusLeafMaxKeys(pageSize, keySize, valueSize int) int {
	return (pageSize - HeaderSize) / (keySize + valueSize + 2)
}
