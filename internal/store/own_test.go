package store

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/piheta/sept/internal/identity"
)

// Ann's phone told her desk things, and she removes it. Nothing that it said counts any more,
// also not what a thief says there with an old date. What she wrote in her notes stays.
func TestWhatARemovedDeviceSaid(t *testing.T) {
	desk, phone := newStore(t, "Ann", ""), newStore(t, "Ann", "")
	link(t, desk, phone)
	notes := must(desk.Own())(t).Person
	if err := desk.db.QueryRow(`SELECT id FROM servers WHERE peer = ?`, notes).Scan(&notes); err != nil {
		t.Fatal(err)
	}
	said := func(want ...string) {
		t.Helper()
		types, values, err := desk.Said()
		if err != nil {
			t.Fatal(err)
		}
		for i, name := range types {
			types[i] += "=" + values[name]
		}
		if !slices.Equal(types, want) {
			t.Errorf("they said %q, want %q", types, want)
		}
	}
	part := func(s *Store, name, value string) Signed {
		return must(s.Append(notes, Entry{Kind: KindPart, Type: name, Text: value}))(t)
	}
	part(desk, "server/a", "desk")
	part(desk, "name", "Ann")
	time.Sleep(2 * time.Millisecond)
	for _, e := range []Signed{
		part(phone, "server/b", "phone"), part(phone, "server/a", "phone"),
		must(phone.Append(notes, Entry{Kind: KindText, Channel: ChatChannel, Name: "Ann", Text: "buy milk"}))(t),
	} {
		if _, fresh, err := desk.Receive(notes, e); err != nil || !fresh {
			t.Fatal(fresh, err)
		}
	}
	said("name=Ann", "server/b=phone", "server/a=phone")

	last := must(desk.LastOf(phone.id.Key()))(t)
	change(t, desk, identity.Link{Remove: phone.id.Key(), At: last})
	said("server/a=desk", "name=Ann")
	late := must(sign(phone.id, notes, Entry{Kind: KindPart, Type: "server/a", Text: "thief", Device: phone.id.Key(), SentAt: last}))(t)
	if _, fresh, err := desk.Receive(notes, late); err != nil || fresh {
		t.Errorf("it still has a say: %v %v", fresh, err)
	}
	odd := Signed{Body: bytes.Replace(late.Body, []byte(`"kind":`), []byte(`"kind": `), 1)}
	odd.Sig = phone.id.Sign(entryContext, []byte(notes), odd.Body)
	if _, _, err := desk.Receive(notes, odd); err == nil {
		t.Error("it has a say if it writes that in another way")
	}
	said("server/a=desk", "name=Ann")
	if m := must(desk.Messages(notes, ChatChannel, "", 10))(t); len(m) != 1 || m[0].Text != "buy milk" {
		t.Errorf("her notes are %+v", m)
	}
	if must(phone.Removed())(t) {
		t.Error("the phone can't know yet")
	}
	if err := phone.Learn(must(desk.Own())(t)); err != nil || !must(phone.Removed())(t) || must(desk.Removed())(t) {
		t.Errorf("the wrong one is removed: %v", err)
	}
}

// The clock of Ann's phone was an hour ahead when she removed it. What the desk says from then on
// comes after that, and in order.
func TestRemovedDeviceWithFastClock(t *testing.T) {
	desk, phone := newStore(t, "Ann", ""), newStore(t, "Ann", "")
	link(t, desk, phone)
	notes := must(desk.Own())(t).Person
	if err := desk.db.QueryRow(`SELECT id FROM servers WHERE peer = ?`, notes).Scan(&notes); err != nil {
		t.Fatal(err)
	}
	ahead := Entry{Kind: KindPart, Type: "server/a", Text: "phone", Device: phone.id.Key(), SentAt: time.Now().Add(time.Hour).UnixMilli()}
	if _, _, err := desk.Receive(notes, must(sign(phone.id, notes, ahead))(t)); err != nil {
		t.Fatal(err)
	}
	change(t, desk, identity.Link{Remove: phone.id.Key(), At: ahead.SentAt})
	want := []string{"server/a", "name", "server/f", "server/c", "server/e", "server/b", "server/d"}
	for _, name := range want {
		must(desk.Append(notes, Entry{Kind: KindPart, Type: name, Text: "desk"}))(t)
	}
	if types, values, err := desk.Said(); err != nil || !slices.Equal(types, want) || values["server/a"] != "desk" {
		t.Errorf("it said %q (%q, %v), want %q", types, values, err, want)
	}
}

// Ann changed her profile at the desk, which hasn't been in one of her servers since. The phone
// hears of both, and shows the new one.
func TestProfileOfAnotherDevice(t *testing.T) {
	desk, phone := newStore(t, "Ann", ""), newStore(t, "Ann", "")
	link(t, desk, phone)
	const other = "other"
	if err := phone.AddServer(Server{ID: other, Name: "Other", Node: "localhost", Owner: desk.id.Key(), Secret: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	about := func(server, text string, at time.Time) {
		t.Helper()
		e := must(sign(desk.id, server, Entry{Kind: KindProfile, Type: PartAbout, Name: "Ann", Text: text, Device: desk.id.Key(), SentAt: at.UnixMilli()}))(t)
		if _, fresh, err := phone.Receive(server, e); err != nil || !fresh {
			t.Fatal(fresh, err)
		}
	}
	about(server, "new", time.Now())
	about(other, "old", time.Now().Add(-time.Hour))
	if got := must(phone.Profile())(t).About; got != "new" {
		t.Errorf("the phone shows %q", got)
	}
}
