package idl

import "testing"

func TestSetDeleteAndCursorRetention(t *testing.T) {
	var set Set[string]
	for range 1_000_000 {
		set.Add("moving")
		set.Delete("moving")
	}
	if set.Len() != 0 || set.head.next != nil || set.tail != set.head {
		t.Fatalf("deleted entries retained: len=%d", set.Len())
	}

	for range 1_000 {
		c := set.Cursor()
		if _, ok := c.Next(); ok {
			t.Fatal("empty cursor returned an entry")
		}
	}
	if len(set.cursors) > 16 {
		t.Fatalf("finished cursors retained: %d", len(set.cursors))
	}
}

func TestSetCursorTracksMutation(t *testing.T) {
	var set Set[string]
	set.Add("a")
	set.Add("b")
	set.Add("c")
	c := set.Cursor()
	if p, ok := c.Next(); !ok || p.Key != "a" {
		t.Fatalf("first entry = %q, %v", p.Key, ok)
	}
	set.Delete("b")
	if p, ok := c.Next(); !ok || p.Key != "c" {
		t.Fatalf("entry after delete = %q, %v", p.Key, ok)
	}

	d := set.Cursor()
	if p, ok := d.Next(); !ok || p.Key != "a" {
		t.Fatalf("cursor first entry = %q, %v", p.Key, ok)
	}
	set.Add("d")
	if p, ok := d.Next(); !ok || p.Key != "c" {
		t.Fatalf("cursor second entry = %q, %v", p.Key, ok)
	}
	if p, ok := d.Next(); !ok || p.Key != "d" {
		t.Fatalf("added entry = %q, %v", p.Key, ok)
	}
}
