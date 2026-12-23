package store

import "testing"

func TestKeepsRunning(t *testing.T) {
	s := newStore(t, "Alice", "")
	if on, err := s.KeepsRunning(); err != nil || !on {
		t.Errorf("at first: %v %v", on, err)
	}
	for _, want := range []bool{false, true, false} {
		if err := s.SetKeepsRunning(want); err != nil {
			t.Fatal(err)
		}
		if on, err := s.KeepsRunning(); err != nil || on != want {
			t.Errorf("got %v (%v), want %v", on, err, want)
		}
	}
}

func TestDirectSetting(t *testing.T) {
	s := newStore(t, "Alice", "")
	for _, want := range []bool{false, true, false} {
		if err := s.SetDirect(want); err != nil {
			t.Fatal(err)
		}
		if on, err := s.Direct(); err != nil || on != want {
			t.Errorf("got %v (%v), want %v", on, err, want)
		}
	}
}
