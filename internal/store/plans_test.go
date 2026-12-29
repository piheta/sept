package store

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func planned(t *testing.T, s *Store) (out []string) {
	t.Helper()
	for _, p := range must(s.Plans(server))(t) {
		out = append(out, p.Name)
	}
	return out
}

func TestPlans(t *testing.T) {
	alice := newStore(t, "Alice", "")
	bob := newStore(t, "Bob", alice.id.Key())
	both := []*Store{alice, bob}
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(time.DateOnly) }
	at := func(n int) string { return time.Now().AddDate(0, 0, n).UTC().Format(time.RFC3339) }
	make := func(s, other *Store, p Plan) string {
		t.Helper()
		plan := add(t, s, Entry{Kind: KindText, Channel: PlanChannel, Text: must(p.Text())(t)})
		receive(t, other, plan)
		return plan.ID(server)
	}
	check := func(want ...string) {
		t.Helper()
		for _, s := range both {
			if got := planned(t, s); !slices.Equal(got, want) {
				t.Errorf("%v, want %v", got, want)
			}
		}
	}
	check()
	make(alice, bob, Plan{Name: "Cabin trip", Start: day(20), End: day(22)})
	game := make(bob, alice, Plan{Name: "  Game  night ", Start: at(1), Channel: "lounge"})
	make(alice, bob, Plan{Name: "Festival", Start: day(-3), End: day(0)})
	today := make(alice, bob, Plan{Name: "Dinner", Start: day(0)})
	make(alice, bob, Plan{Name: "Last week", Start: at(-7)})
	make(alice, bob, Plan{Name: "Yesterday", Start: day(-2), End: day(-1)})
	receive(t, bob, add(t, alice, Entry{Kind: KindText, Channel: PlanChannel, Text: "no plan"}),
		add(t, alice, Entry{Kind: KindText, Channel: PlanChannel, Text: `{"name": "No day", "start": "soon"}`}))
	check("Festival", "Dinner", "Game night", "Cabin trip")

	// Who comes, in the order in which they said so.
	come := func(s, other *Store, off bool) {
		receive(t, other, add(t, s, Entry{Kind: KindReact, Target: game, Emote: Going, Off: off}))
		time.Sleep(2 * time.Millisecond)
	}
	come(bob, alice, false)
	come(alice, bob, false)
	come(bob, alice, true)
	come(bob, alice, false)
	for _, s := range both {
		p := must(s.Plans(server))(t)[2]
		if p.ID != game || p.Key != bob.id.Key() || p.Channel != "lounge" || p.End != "" ||
			!slices.Equal(p.Going, []string{alice.id.Key(), bob.id.Key()}) {
			t.Errorf("%+v", p)
		}
	}

	// Only whoever made one can change it or take it back.
	for _, s := range both {
		other := both[1-slices.Index(both, s)]
		receive(t, other, add(t, s, Entry{Kind: KindEdit, Target: game, Text: must(Plan{Name: "Moved by " + must(s.Name())(t), Start: day(30)}.Text())(t)}))
	}
	if _, err := bob.Append(server, Entry{Kind: KindDelete, Target: today}); err == nil {
		t.Error("Bob takes hers back")
	}
	receive(t, bob, add(t, alice, Entry{Kind: KindDelete, Target: today}))
	check("Festival", "Cabin trip", "Moved by Bob")

	// They are no messages of a channel that anyone sees.
	if found := must(alice.Search(server, "Cabin", 10))(t); len(found) > 0 {
		t.Errorf("found %+v", found)
	}
	receive(t, bob, add(t, alice, Entry{Kind: KindPart, Type: PartPin + game}))
	if got := pinned(t, bob); len(got) > 0 {
		t.Errorf("pinned %v", got)
	}
}

func TestPlanText(t *testing.T) {
	for name, p := range map[string]Plan{
		"no name":     {Start: "2027-01-16"},
		"long name":   {Name: strings.Repeat("x", MaxName+1), Start: "2027-01-16"},
		"no day":      {Name: "Trip"},
		"no such day": {Name: "Trip", Start: "2027-02-30"},
		"backwards":   {Name: "Trip", Start: "2027-01-16", End: "2027-01-15"},
	} {
		if text, err := p.Text(); err == nil {
			t.Errorf("%s was accepted: %s", name, text)
		}
	}
	for _, text := range []string{"", "null", `[]`, `{"name":"Trip"}`, `{"name":"","start":"2027-01-16"}`} {
		if p, err := ReadPlan(text); err == nil {
			t.Errorf("%q is %+v", text, p)
		}
	}
	// A later version may say more.
	if p, err := ReadPlan(`{"name":"Trip","start":"2027-01-16","end":"late","place":"Oslo"}`); err != nil || p.Name != "Trip" || p.End != "" {
		t.Errorf("read %+v, %v", p, err)
	}
}

// A trip is on the same days for everyone, and a call at the same moment.
func TestPlanElsewhere(t *testing.T) {
	defer func(zone *time.Location) { time.Local = zone }(time.Local)
	for zone, want := range map[int]string{-8: "2027-01-15 13:30", 0: "2027-01-15 21:30", 9: "2027-01-16 06:30"} {
		time.Local = time.FixedZone("", zone*60*60)
		if at, _, err := (Plan{Start: "2027-01-15T21:30:00Z"}).begins(); err != nil || at.Format("2006-01-02 15:04") != want {
			t.Errorf("at %s, want %s, %v", at, want, err)
		}
		if at, first, err := (Plan{Start: "2027-01-16"}).begins(); err != nil || first != "2027-01-16" || at.Hour() != 0 {
			t.Errorf("on %s at %s, %v", first, at, err)
		}
	}
	// Where it is the next day by then, the only day of a late one is over before it begins.
	time.Local = time.FixedZone("", 9*60*60)
	s := newStore(t, "Alice", "")
	add(t, s, Entry{Kind: KindText, Channel: PlanChannel, Text: `{"name": "Stars", "start": "2099-01-15T21:30:00Z", "end": "2099-01-15"}`})
	if p := must(s.Plans(server))(t); len(p) != 1 || p[0].End != "" {
		t.Errorf("%+v", p)
	}
}
