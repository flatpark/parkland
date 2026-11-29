// Package ghash reproduces the iteration order of a GLib GHashTable keyed by
// strings (g_str_hash / g_str_equal).
//
// flatpak serialises several parts of a permission context (filesystems,
// persistent paths, environment, bus policies, USB queries, generic policies)
// by iterating a GHashTable, so the order of entries in an override file
// written by `flatpak override` is the bucket order of that table. To write
// byte-identical files we keep the same bucket layout: this is a port of the
// open-addressing table in glib/ghash.c (GLib 2.90.1; the algorithm has been
// unchanged since the in-place resize rewrite in GLib 2.59): the hash is
// multiplied by 11 modulo a prime below the table size, collisions probe
// quadratically modulo the power-of-two size, removals leave tombstones, and
// the table is resized in place by g_hash_table_resize.
//
// Only what flatpak uses is implemented: insert (g_hash_table_insert, which
// keeps the existing key and its bucket), lookup, remove, remove-all and
// iteration in bucket order.
package ghash

const (
	minShift  = 3 // HASH_TABLE_MIN_SHIFT, 8 buckets
	unused    = 0 // UNUSED_HASH_VALUE
	tombstone = 1 // TOMBSTONE_HASH_VALUE
)

// primeMod is prime_mod[] from ghash.c: the first prime below each power of two.
var primeMod = [...]uint32{
	1, 2, 3, 7, 13, 31, 61, 127, 251, 509, 1021, 2039, 4093, 8191, 16381, 32749,
	65521, 131071, 262139, 524287, 1048573, 2097143, 4194301, 8388593, 16777213,
	33554393, 67108859, 134217689, 268435399, 536870909, 1073741789, 2147483647,
}

// StrHash is g_str_hash: djb2 over *signed* chars, so bytes >= 0x80 subtract.
func StrHash(s string) uint32 {
	h := uint32(5381)
	for i := 0; i < len(s); i++ {
		h = (h << 5) + h + uint32(int32(int8(s[i])))
	}
	return h
}

// Table is a string-keyed hash table with GLib's bucket layout.
// The zero value is not usable; call New.
type Table[V any] struct {
	size      uint32
	mod       uint32
	mask      uint32
	nnodes    uint32
	noccupied uint32 // nnodes + tombstones
	hashes    []uint32
	keys      []string
	values    []V
}

// New returns an empty table (g_hash_table_new_full + setup_storage).
func New[V any]() *Table[V] {
	t := &Table[V]{}
	t.setShift(minShift)
	t.hashes = make([]uint32, t.size)
	t.keys = make([]string, t.size)
	t.values = make([]V, t.size)
	return t
}

func (t *Table[V]) setShift(shift uint32) {
	t.size = 1 << shift
	t.mod = primeMod[shift]
	t.mask = t.size - 1
}

func closestShift(n uint32) uint32 {
	var i uint32
	for ; n != 0; i++ {
		n >>= 1
	}
	return i
}

func (t *Table[V]) setShiftFromSize(size uint32) {
	shift := closestShift(size)
	if shift < minShift {
		shift = minShift
	}
	t.setShift(shift)
}

func (t *Table[V]) hashToIndex(hash uint32) uint32 {
	return (hash * 11) % t.mod
}

// lookupNode is g_hash_table_lookup_node: the bucket holding key, or the
// bucket where it would be inserted (the first tombstone on the probe path,
// else the first unused bucket).
func (t *Table[V]) lookupNode(key string) (index, hash uint32) {
	hash = StrHash(key)
	if hash < 2 {
		hash = 2
	}
	index = t.hashToIndex(hash)
	nodeHash := t.hashes[index]
	var firstTombstone uint32
	haveTombstone := false
	var step uint32
	for nodeHash != unused {
		if nodeHash == hash {
			if t.keys[index] == key {
				return index, hash
			}
		} else if nodeHash == tombstone && !haveTombstone {
			firstTombstone = index
			haveTombstone = true
		}
		step++
		index = (index + step) & t.mask
		nodeHash = t.hashes[index]
	}
	if haveTombstone {
		return firstTombstone, hash
	}
	return index, hash
}

// Insert is g_hash_table_insert: a new key goes to its bucket; an existing
// key keeps its bucket and only the value changes. Reports whether the key
// was new.
func (t *Table[V]) Insert(key string, value V) bool {
	index, hash := t.lookupNode(key)
	old := t.hashes[index]
	if old >= 2 {
		t.values[index] = value
		return false
	}
	t.hashes[index] = hash
	t.keys[index] = key
	t.values[index] = value
	t.nnodes++
	if old == unused {
		t.noccupied++
		t.maybeResize()
	}
	return true
}

// Lookup returns the value stored for key.
func (t *Table[V]) Lookup(key string) (V, bool) {
	index, _ := t.lookupNode(key)
	if t.hashes[index] >= 2 {
		return t.values[index], true
	}
	var zero V
	return zero, false
}

// Contains reports whether key is in the table.
func (t *Table[V]) Contains(key string) bool {
	_, ok := t.Lookup(key)
	return ok
}

// Remove is g_hash_table_remove: leaves a tombstone, then maybe resizes.
func (t *Table[V]) Remove(key string) bool {
	index, _ := t.lookupNode(key)
	if t.hashes[index] < 2 {
		return false
	}
	t.hashes[index] = tombstone
	var zero V
	t.keys[index] = ""
	t.values[index] = zero
	t.nnodes--
	t.maybeResize()
	return true
}

// RemoveAll is g_hash_table_remove_all. With destroy notifiers (which every
// flatpak table has) GLib sets up fresh minimum-size storage; without them it
// clears the arrays and then shrinks to the minimum size. Both end as an
// empty table of 8 buckets.
func (t *Table[V]) RemoveAll() {
	if t.nnodes == 0 {
		// GLib returns early here and keeps any tombstones; maybe_resize
		// may still shrink the table.
		t.maybeResize()
		return
	}
	*t = *New[V]()
}

// Len is g_hash_table_size.
func (t *Table[V]) Len() int { return int(t.nnodes) }

// Keys returns the keys in bucket order (GHashTableIter order, also the
// order of g_hash_table_get_keys_as_array).
func (t *Table[V]) Keys() []string {
	out := make([]string, 0, t.nnodes)
	for i := uint32(0); i < t.size; i++ {
		if t.hashes[i] >= 2 {
			out = append(out, t.keys[i])
		}
	}
	return out
}

// Each calls f for every entry in bucket order.
func (t *Table[V]) Each(f func(key string, value V)) {
	for i := uint32(0); i < t.size; i++ {
		if t.hashes[i] >= 2 {
			f(t.keys[i], t.values[i])
		}
	}
}

// Clone returns a copy with the same bucket layout.
func (t *Table[V]) Clone() *Table[V] {
	c := *t
	c.hashes = append([]uint32(nil), t.hashes...)
	c.keys = append([]string(nil), t.keys...)
	c.values = append([]V(nil), t.values...)
	return &c
}

// maybeResize is g_hash_table_maybe_resize.
func (t *Table[V]) maybeResize() {
	size := t.size
	if (size > 1<<minShift && (size-1)/4 >= t.nnodes) ||
		(size <= t.noccupied+(t.noccupied/16)) {
		t.resize()
	}
}

// resize is g_hash_table_resize with the in-place relocation of
// DEFINE_RESIZE_FUNC (resize_map): entries are walked in old bucket order and
// each one is moved to its new home, evicting whatever unrelocated entry sits
// there, which is then placed in turn.
func (t *Table[V]) resize() {
	oldSize := t.size
	t.setShiftFromSize(t.nnodes + t.nnodes/3)

	var bitmapLen uint32
	if t.size > oldSize {
		hashes := make([]uint32, t.size)
		copy(hashes, t.hashes)
		keys := make([]string, t.size)
		copy(keys, t.keys)
		values := make([]V, t.size)
		copy(values, t.values)
		t.hashes, t.keys, t.values = hashes, keys, values
		bitmapLen = t.size
	} else {
		bitmapLen = oldSize
	}
	relocated := make([]bool, bitmapLen)

	for i := uint32(0); i < oldSize; i++ {
		nodeHash := t.hashes[i]
		if nodeHash < 2 {
			t.hashes[i] = unused
			continue
		}
		if relocated[i] {
			continue
		}
		t.hashes[i] = unused
		key, value := t.keys[i], t.values[i]
		var zero V
		t.keys[i], t.values[i] = "", zero

		for {
			var step uint32
			hv := t.hashToIndex(nodeHash)
			for relocated[hv] {
				step++
				hv = (hv + step) & t.mask
			}
			relocated[hv] = true
			replaced := t.hashes[hv]
			t.hashes[hv] = nodeHash
			if replaced < 2 {
				t.keys[hv], t.values[hv] = key, value
				break
			}
			nodeHash = replaced
			key, t.keys[hv] = t.keys[hv], key
			value, t.values[hv] = t.values[hv], value
		}
	}

	if t.size < oldSize {
		t.hashes = t.hashes[:t.size:t.size]
		t.keys = t.keys[:t.size:t.size]
		t.values = t.values[:t.size:t.size]
	}
	t.noccupied = t.nnodes
}
