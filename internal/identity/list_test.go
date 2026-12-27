package identity

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	Settled = 0 // the others don't wait, see TestNewDeviceWaits
	m.Run()
}

// seeds are for tests that try things in many orders. Signatures take long to check.
func seeds(n uint64) uint64 {
	if testing.Short() {
		return n / 5
	}
	return n
}

type device struct {
	*Identity
	list List // what it knows
}

// newDevice always gives the same one for a number. Without a person, it is the first of its own.
func newDevice(n int, person string) *device {
	id := fromSeed(binary.BigEndian.AppendUint64(make([]byte, ed25519.SeedSize-8), uint64(n)))
	if person == "" {
		person = id.Key()
	}
	return &device{id, List{Person: person}}
}

func (d *device) change(link Link) Link {
	link = d.Change(d.list, link)
	d.list.Merge([]Link{link})
	return link
}

func (d *device) add(other *device, at int64) Link {
	return d.change(Link{At: at, Add: other.Key(), Yes: other.Join(d.list.Person)})
}

func (d *device) remove(other *device, at int64) Link {
	return d.change(Link{At: at, Remove: other.Key()})
}

func (d *device) hears(others ...*device) {
	for _, o := range others {
		d.list.Merge(o.list.Links)
	}
}

func expect(t *testing.T, what string, l List, devices ...*device) {
	t.Helper()
	var want []string
	for _, d := range devices {
		want = append(want, d.Key())
	}
	slices.Sort(want)
	if on, _ := l.Devices(); !slices.Equal(slices.Sorted(slices.Values(on)), want) {
		t.Errorf("%s: %d devices on the list %.5q, want %d %.5q", what, len(on), on, len(want), want)
	}
}

// says is what a list comes to, whatever the order in which someone heard of it.
func says(l List) string {
	on, out := l.Devices()
	slices.Sort(on)
	return fmt.Sprint(on, out)
}

func TestDevices(t *testing.T) {
	desk := newDevice(1, "")
	person := desk.Key()
	phone, laptop, thief := newDevice(2, person), newDevice(3, person), newDevice(4, person)
	friend := List{Person: person}
	expect(t, "alone", friend, desk)

	// Two devices each add one without hearing from each other.
	desk.add(phone, 10)
	phone.hears(desk)
	desk.add(laptop, 20)
	expect(t, "the phone doesn't know yet", phone.list, desk, phone)
	friend.Merge(desk.list.Links)
	expect(t, "all three", friend, desk, phone, laptop)
	phone.hears(desk)
	laptop.hears(desk)

	// Nobody gets in without their own yes, or by someone who isn't on the list or only says so.
	forged := desk.Change(desk.list, Link{At: 30, Add: thief.Key(), Yes: thief.Join("someone else")})
	stranger := thief.Change(desk.list, Link{At: 30, Add: thief.Key(), Yes: thief.Join(person)})
	posing := desk.Change(desk.list, Link{At: 30, Add: thief.Key(), Yes: thief.Join(person)})
	posing.Sig = thief.Sign(linkContext, []byte(person), posing.body)
	both := desk.Change(desk.list, Link{At: 30, Add: thief.Key(), Yes: thief.Join(person), Remove: laptop.Key()})
	long := desk.Change(desk.list, Link{At: 30, Remove: laptop.Key(), Keep: []string{strings.Repeat("x", maxLink)}})
	for i, link := range []Link{forged, stranger, posing, both, long} {
		if friend.Merge([]Link{link}) {
			t.Errorf("%d counts", i)
		}
	}

	// The first device goes, and with it everything it says from then on.
	phone.remove(desk, 100)
	friend.Merge(phone.list.Links)
	expect(t, "without the first", friend, phone, laptop)
	other := List{Person: person}
	other.Merge([]Link{desk.Change(desk.list, Link{At: 11, Add: phone.Key(), Yes: phone.Join(person)})})
	other.Merge(phone.list.Links)
	expect(t, "for who heard first that it added the phone on another day", other, phone, laptop)
	if friend.Merge([]Link{desk.add(thief, 50), desk.remove(phone, 51), desk.remove(laptop, 52)}) {
		t.Error("a removed device still has a say")
	}
	friend.Merge([]Link{phone.Change(phone.list, Link{At: 200, Add: desk.Key(), Yes: desk.Join(person)})})
	expect(t, "a removed key doesn't come back", friend, phone, laptop)
	if _, out := friend.Devices(); out[person] != 100 {
		t.Errorf("the first device counts until %d", out[person])
	}

	// The person goes on without it. A device can also remove itself.
	laptop.hears(phone)
	tablet := newDevice(5, person)
	laptop.add(tablet, 300)
	tablet.hears(laptop)
	tablet.remove(tablet, 301)
	friend.Merge(laptop.list.Links)
	expect(t, "the laptop adds one", friend, phone, laptop, tablet)
	friend.Merge(tablet.list.Links)
	if friend.Merge([]Link{tablet.remove(phone, 302)}) {
		t.Error("it still has a say")
	}
	expect(t, "it removes itself", friend, phone, laptop)

	// What the list says can be passed on, and shown in part.
	data, _ := json.Marshal(friend)
	var copied List
	if err := json.Unmarshal(data, &copied); err != nil {
		t.Fatal(err)
	}
	again := List{Person: person}
	again.Merge(copied.Links)
	expect(t, "a copy", again, phone, laptop)
	proof, shown := List{Person: person}, List{Person: person}
	proof.Merge(friend.Proof(tablet.Key(), laptop.Key()).Links)
	expect(t, "what shows that both belonged", proof, desk, laptop, tablet)
	if n := len(friend.Proof(tablet.Key(), laptop.Key()).Links); n != 2 {
		t.Errorf("that takes %d links", n)
	}
	shown.Merge(friend.Shown().Links)
	expect(t, "what shows who is out", shown, phone, laptop)
}

// A thief has a device, adds two of his own, which also add each other, and throws out the
// others, one by one. The last one can still undo all of that.
func TestThiefIsFast(t *testing.T) {
	desk := newDevice(1, "")
	person := desk.Key()
	phone, laptop, his, more := newDevice(2, person), newDevice(3, person), newDevice(4, person), newDevice(5, person)
	desk.add(phone, 1)
	desk.add(laptop, 2)
	phone.hears(desk)
	laptop.hears(desk)
	friend, late := desk.list, desk.list

	desk.add(his, 10)
	his.hears(desk)
	his.add(more, 10)
	more.hears(his)
	more.add(his, 10)
	desk.hears(more)
	desk.remove(laptop, 11)
	friend.Merge(desk.list.Links)
	expect(t, "for now", friend, desk, phone, his, more)
	phone.remove(desk, 12) // it hasn't heard of either
	friend.Merge(phone.list.Links)
	expect(t, "the phone was in time", friend, phone, laptop)
	his.list = desk.list
	if friend.Merge([]Link{his.remove(phone, 13)}) {
		t.Error("his own device has a say")
	}
	late.Merge(phone.list.Links)
	late.Merge(his.list.Links)
	expect(t, "someone who hears it the other way round", late, phone, laptop)

	// Had he thrown out the phone first, it would be his.
	other := newDevice(1, "")
	other.list = laptop.list
	other.remove(phone, 11)
	early := laptop.list
	early.Merge(other.list.Links)
	early.Merge(phone.list.Links)
	expect(t, "who comes first", early, desk, laptop)
}

// What people end up with doesn't depend on the order in which they hear of things, unless
// devices remove each other. Here none removes one that came before it.
func TestAnyOrder(t *testing.T) {
	for seed := range seeds(100) {
		r := rand.New(rand.NewPCG(seed, 1))
		first := newDevice(0, "")
		all := []*device{first}
		var links []Link
		for at := range int64(4 + r.IntN(14)) {
			i := r.IntN(len(all))
			d := all[i]
			on, _ := d.list.Devices()
			if !slices.Contains(on, d.Key()) {
				continue // it knows that it's out
			}
			switch n := r.IntN(10); {
			case n < 4 && len(all) < 9:
				next := newDevice(len(all), first.Key())
				links = append(links, d.add(next, at))
				next.hears(d)
				all = append(all, next)
			case n < 6 && i+1 < len(all):
				if other := all[i+1+r.IntN(len(all)-i-1)]; slices.Contains(on, other.Key()) {
					links = append(links, d.remove(other, at))
				}
			default:
				d.hears(all[r.IntN(len(all))])
			}
		}
		var want string
		for range 8 {
			l := List{Person: first.Key()}
			inPieces(r, links, func(some []Link) { l.Merge(some) })
			l.Merge(links) // what the sender knew
			got := fmt.Sprint(says(l), len(l.Links))
			if want == "" {
				want = got
			}
			if got != want {
				t.Fatalf("seed %d: %s\nor %s", seed, got, want)
			}
		}
	}
}

// inPieces passes on links in any order, a few at a time.
func inPieces(r *rand.Rand, links []Link, hear func(some []Link)) {
	r.Shuffle(len(links), func(i, j int) { links[i], links[j] = links[j], links[i] })
	for rest := links; len(rest) > 0; {
		n := 1 + r.IntN(len(rest))
		hear(rest[:n])
		rest = rest[n:]
	}
}

// Devices with changed apps add and remove each other at will, also twice and in rings. Friends
// hear of that in any order, and see different devices until they go by the same ids. Then one
// of the devices removes another. That has no say any more, whatever its app claims to know.
func TestSettle(t *testing.T) {
	disputes := 0
	for seed := range seeds(100) {
		r := rand.New(rand.NewPCG(seed, 3))
		first := newDevice(0, "")
		person, all := first.Key(), []*device{first}
		for i := range 2 + r.IntN(6) {
			all = append(all, newDevice(i+1, person))
		}
		var links []Link
		say := func(by *device) {
			link, other := Link{At: r.Int64N(1000), Keep: []string{}}, all[r.IntN(len(all))]
			if r.IntN(5) < 3 {
				link.Add, link.Yes = other.Key(), other.Join(person)
			} else {
				link.Remove = other.Key()
				for _, old := range links {
					if old.By == link.Remove && r.IntN(2) == 0 {
						link.Keep = append(link.Keep, old.ID(person))
					}
				}
			}
			links = append(links, by.Change(List{Person: person}, link))
		}
		for range 5 + r.IntN(35) {
			say(all[r.IntN(len(all))])
		}
		var ids []string
		hear := func() List {
			heard := slices.Clone(links)
			for _, link := range links { // someone may spoil what others say
				link.Sig = []byte("not theirs")
				heard = append(heard, link)
			}
			r.Shuffle(len(heard), func(i, j int) { heard[i], heard[j] = heard[j], heard[i] })
			return Settle(person, ids, heard)
		}
		// The owner of a server goes by what they heard, and makes a new key for every removal.
		settle := func(owner List) List {
			for keys := 0; slices.ContainsFunc(owner.Links, func(link Link) bool {
				return link.Remove != "" && !slices.Contains(ids, link.ID(person))
			}); keys++ {
				if keys == 5 {
					t.Fatalf("seed %d: every new key calls for the next", seed)
				}
				ids = owner.IDs()
				owner = hear()
			}
			for range 5 {
				if got := says(hear()); got != says(owner) {
					t.Fatalf("seed %d: friends have different devices: %s\nor %s", seed, got, says(owner))
				}
			}
			return owner
		}
		if says(hear()) != says(hear()) {
			disputes++
		}
		list := settle(hear())
		on, _ := list.Devices()
		if len(on) < 2 {
			continue
		}
		find := func(key string) *device {
			return all[slices.IndexFunc(all, func(d *device) bool { return d.Key() == key })]
		}
		mine, stolen, his := find(on[1]), find(on[0]), newDevice(100, person)
		links = append(links, mine.Change(list, Link{At: 1000, Remove: stolen.Key(), Keep: list.Proof(mine.Key()).IDs()}))
		list = settle(hear())
		if on, _ := list.Devices(); slices.Contains(on, stolen.Key()) {
			t.Fatalf("seed %d: it's still there", seed)
		}
		all = append(all, his)
		links = append(links, stolen.Change(list, Link{At: r.Int64N(2000), Add: his.Key(), Yes: his.Join(person)}))
		for range 10 {
			say(stolen)
			say(his)
		}
		settle(list)
	}
	if t.Logf("friends had different devices at first %d times", disputes); disputes == 0 {
		t.Error("that isn't much of a test")
	}
}

// Three devices each added one, and that removes the next of the three, with what it added. So
// each undoes the one after. That has to end after a few new keys. And those can't name what
// strangers said.
func TestRing(t *testing.T) {
	desk := newDevice(0, "")
	person := desk.Key()
	var links []Link
	for i := range 3 {
		desk.add(newDevice(1+i, person), 1)
		links = append(links, newDevice(1+i, person).add(newDevice(4+i, person), 2),
			newDevice(4+i, person).remove(newDevice(1+(i+1)%3, person), 3))
	}
	links = append(links, desk.list.Links...)
	var list List
	for range 4 {
		list = Settle(person, list.IDs(), links)
	}
	if got := Settle(person, list.IDs(), links); says(got) != says(list) {
		t.Errorf("it goes on: %s\nwas %s", says(got), says(list))
	}
	stranger, other := newDevice(7, person), newDevice(8, person)
	list.Links = append(list.Links, stranger.add(other, 1), other.add(stranger, 1), stranger.remove(desk, 4))
	if on, _ := Settle(person, list.IDs(), list.Links).Devices(); !slices.Contains(on, person) {
		t.Error("a stranger removed the desk")
	}
}

// Someone talks Ann into adding his device. It can't remove hers before she notices.
func TestNewDeviceWaits(t *testing.T) {
	Settled = 24 * time.Hour
	defer func() { Settled = 0 }()
	const hour = int64(time.Hour / time.Millisecond)
	now := time.Now().UnixMilli()
	desk := newDevice(1, "")
	person := desk.Key()
	phone, his, other, last := newDevice(2, person), newDevice(3, person), newDevice(4, person), newDevice(5, person)
	desk.add(phone, now-100*hour)
	desk.add(his, now-23*hour)
	phone.hears(desk)
	his.hears(desk)
	friend := desk.list

	// Not at once, not with a later date, and not with a device that he says is older.
	soon, late := his.Change(his.list, Link{At: now, Remove: desk.Key()}), his.Change(his.list, Link{At: now + 2*hour, Remove: desk.Key()})
	if friend.Merge([]Link{soon, late}) {
		t.Error("it didn't have to wait")
	}
	if friend.Early(List{Links: []Link{soon}}) || !friend.Early(List{Links: []Link{late}}) {
		t.Error("only the later one can count tomorrow")
	}
	named := append(slices.Clone(friend.Links), soon)
	expect(t, "a key that he made doesn't help", Settle(person, List{Person: person, Links: named}.IDs(), named), desk, phone, his)
	added := his.Change(his.list, Link{At: now - 90*hour, Add: other.Key(), Yes: other.Join(person)})
	friend.Merge([]Link{added, other.Change(his.list, Link{At: now, Remove: desk.Key()})})
	expect(t, "a second device doesn't help", friend, desk, phone, his, other)
	added = his.Change(his.list, Link{At: math.MaxInt64, Add: last.Key(), Yes: last.Join(person)})
	friend.Merge([]Link{added, last.Change(his.list, Link{At: now, Remove: desk.Key()}), his.Change(his.list, Link{At: math.MinInt64, Remove: desk.Key()})})
	expect(t, "nor do the first and the last date that there are", friend, desk, phone, his, other, last)

	if friend.Merge([]Link{his.Change(his.list, Link{At: now, Add: person, Yes: desk.Join(person)})}) {
		t.Error("he can make the first device a new one")
	}

	// The older ones don't have to wait, also if their clock is ahead. What he did goes with his.
	phone.remove(his, now+2*hour)
	if friend.Early(phone.list) {
		t.Error("the phone has to wait")
	}
	friend.Merge(phone.list.Links)
	expect(t, "she noticed", friend, desk, phone)

	// A device can always remove itself.
	desk.hears(phone)
	desk.add(other, now)
	other.hears(desk)
	other.remove(other, now)
	expect(t, "it removed itself", other.list, desk, phone)
}

// A thief makes the list as long as he can, with devices that each remove as many as they can.
// Friends have to cope with that. Then the desk takes back all that the stolen one did, and the
// list is short again, also for those whose key names every link.
func TestLongList(t *testing.T) {
	desk := newDevice(1000, "")
	person := desk.Key()
	tablet, stolen, next := newDevice(1001, person), newDevice(1002, person), newDevice(1003, person)
	desk.add(tablet, 1)
	desk.add(stolen, 1)
	stolen.hears(desk)
	his := []*device{tablet}
	for i := range 60 {
		his = append(his, newDevice(i, person))
		stolen.add(his[i+1], 2)
	}
	list := stolen.list
	for i := len(his) - 1; i > 0; i-- { // the last ones first, so that all of it counts
		for j := range i {
			list.Merge([]Link{his[i].Change(list, Link{At: 3, Remove: his[j].Key()})})
		}
	}
	friend, start := List{Person: person}, time.Now()
	friend.Merge(list.Links)
	if took := time.Since(start); len(friend.Links) != 630 || took > 20*time.Second {
		t.Errorf("%d links took %v", len(friend.Links), took)
	}

	desk.list = list
	desk.change(Link{At: 4, Remove: stolen.Key(), Keep: []string{}})
	desk.add(next, 5)
	friend = Settle(person, list.IDs(), slices.Concat(list.Links, desk.list.Links))
	expect(t, "there is room again", friend, desk, next)
	if len(friend.Links) != 5 { // three that the desk added, one that it removed, and the tablet's removal
		t.Errorf("there are still %d links", len(friend.Links))
	}
}

func TestSeal(t *testing.T) {
	ann, bob := newDevice(1, ""), newDevice(2, "")
	sealed, err := SealFor(ann.SealKey(), "test", []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ann.Unseal("test", sealed); err != nil || !bytes.Equal(got, []byte("hello")) {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := ann.Unseal("something else", sealed); err == nil {
		t.Error("it opens for another purpose")
	}
	if _, err := bob.Unseal("test", sealed); err == nil {
		t.Error("it opens for someone else")
	}
	// The key of a device never changes, as others keep it. One of a kind that we don't know is
	// no reason to crash.
	if sum := fmt.Sprintf("%x", sha256.Sum256(ann.SealKey())); sum != "6cf34a8583b059f018660a43f13cd8df5c3c6dd24f139fff86d0be9abccf231a" {
		t.Errorf("another key: %s", sum)
	}
	for _, key := range [][]byte{nil, {1}, {0xff, 0xff, 1, 2}, ann.SealKey()[:100]} {
		if _, err := SealFor(key, "test", nil); err == nil {
			t.Errorf("sealed with %x", key[:min(len(key), 4)])
		}
	}
}
