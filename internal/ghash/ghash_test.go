package ghash

import (
	"fmt"
	"math/rand"
	"testing"
)

func TestStrHash(t *testing.T) {
	cases := map[string]uint32{
		"":     5381,
		"a":    5381*33 + 'a',
		"ab":   (5381*33+'a')*33 + 'b',
		"\xff": 5381*33 - 1, // signed char, as in g_str_hash
	}
	for s, want := range cases {
		if got := StrHash(s); got != want {
			t.Errorf("StrHash(%q) = %d, want %d", s, got, want)
		}
	}
}

// The table behaves as a set/map under random inserts and removals, across
// resizes in both directions (the bucket order itself is checked against
// real flatpak output in internal/perms).
func TestTableConsistency(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	tab := New[int]()
	model := map[string]int{}
	for i := 0; i < 20000; i++ {
		k := fmt.Sprintf("k%d", r.Intn(300))
		switch r.Intn(5) {
		case 0, 1, 2:
			tab.Insert(k, i)
			model[k] = i
		case 3:
			if tab.Remove(k) != (func() bool { _, ok := model[k]; return ok })() {
				t.Fatalf("Remove(%s) disagrees", k)
			}
			delete(model, k)
		case 4:
			if r.Intn(200) == 0 {
				tab.RemoveAll()
				model = map[string]int{}
			}
		}
		if tab.Len() != len(model) {
			t.Fatalf("Len = %d, model %d", tab.Len(), len(model))
		}
	}
	keys := tab.Keys()
	if len(keys) != len(model) {
		t.Fatalf("Keys has %d, model %d", len(keys), len(model))
	}
	for _, k := range keys {
		v, ok := tab.Lookup(k)
		if !ok || v != model[k] {
			t.Fatalf("Lookup(%s) = %d,%v want %d", k, v, ok, model[k])
		}
	}
	c := tab.Clone()
	c.Insert("new-key", 1)
	if tab.Contains("new-key") {
		t.Fatal("Clone shares storage")
	}
}

func TestInsertKeepsBucket(t *testing.T) {
	tab := New[string]()
	for _, k := range []string{"one", "two", "three", "four"} {
		tab.Insert(k, k)
	}
	before := tab.Keys()
	tab.Insert("two", "again")
	if after := tab.Keys(); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("re-insert moved a key: %v -> %v", before, after)
	}
	if v, _ := tab.Lookup("two"); v != "again" {
		t.Fatalf("value not replaced: %q", v)
	}
}
