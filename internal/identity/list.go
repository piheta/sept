package identity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"time"
)

// A person is a list of devices, each with a key of its own. Their id is the key of the
// first, and stays that for good, also when that device is gone. If they have words, see
// words.go, it comes from those, and the first device is like any other.
//
// Any device on the list can add others and remove them, and there is nobody else to ask
// who belongs to a person. So the changes prove themselves: each is signed by a device
// that was on the list, or by the words. They can come in any order and from anyone. Everyone
// has to come to the same list, so changing what counts here takes an update for all apps at
// once.

// Link is one change to a person's list. All of it but Sig and Words is signed, as JSON, and
// that is kept as it came. So later versions can add something to it.
type Link struct {
	By  string `json:"by"` // the device that made it, or the person if their words did
	At  int64  `json:"at"`
	Add string `json:"add,omitempty"` // a device that joins
	Yes []byte `json:"yes,omitempty"` // from that one, see Join
	// Remove is a device that is out. What it writes after At doesn't count. Of its own
	// links only those do that By knew: Keep has their ids.
	Remove string   `json:"remove,omitempty"`
	Keep   []string `json:"keep,omitempty"`
	Sig    []byte   `json:"-"`
	Words  []byte   `json:"-"` // the key of the words, if they signed. They only add devices
	body   []byte
	sure   bool // that it's valid, as that was checked before
}

type signedLink struct {
	Body  []byte `json:"b"`
	Sig   []byte `json:"s"`
	Words []byte `json:"w,omitempty"`
}

func (l Link) MarshalJSON() ([]byte, error) { return json.Marshal(signedLink{l.body, l.Sig, l.Words}) }

func (l *Link) UnmarshalJSON(data []byte) error {
	type plain Link // without these methods
	var s signedLink
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	l.body, l.Sig, l.Words = s.Body, s.Sig, s.Words
	return json.Unmarshal(s.Body, (*plain)(l))
}

func (l *Link) write() {
	type plain Link
	l.body, _ = json.Marshal((*plain)(l)) // strings and numbers always marshal
}

func (l Link) signed(person string) []byte {
	return frame(linkContext, [][]byte{[]byte(person), l.body})
}

const (
	linkContext = "sept-link-v1"
	joinContext = "sept-join-v1"
)

// ID names a link by what was signed.
func (l Link) ID(person string) string {
	sum := sha256.Sum256(l.signed(person))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// valid tells whether a link says one thing, and is from who it says. The first device can't be
// added again, or it would count as a new one.
func (l Link) valid(person string) bool {
	return (l.Add == "") != (l.Remove == "") && l.At >= 0 && len(l.body) <= maxLink &&
		(l.Words == nil && VerifyRaw(l.By, l.signed(person), l.Sig) || l.By == person && l.Add != "" && l.signedByWords(person)) &&
		(l.Add == "" || l.Add != person && Verify(l.Add, joinContext, l.Yes, []byte(person)))
}

// settled tells whether who made a link was on the list, and for long enough if it removes
// another device, see Settled. One that the words added doesn't have to wait, and can't be removed
// by those from before. The words only add devices, and nobody has checked yet who signed this.
func (l Link) settled(joined map[string]place) bool {
	by, known := joined[l.By]
	other := joined[l.Remove]
	return l.Words != nil && l.Add != "" || known && (l.Remove == "" || l.Remove == l.By ||
		(other.Words == nil || by.since >= other.At) && (by.Words != nil || min(l.At, now())-by.At >= Settled.Milliseconds()))
}

// Join signs that this device wants to belong to a person. Nobody can add it otherwise.
func (i *Identity) Join(person string) []byte { return i.Sign(joinContext, []byte(person)) }

// Change signs a link. One that removes a device keeps all links by that which we know, or if it
// says what to keep, then that and all those that it removed.
func (i *Identity) Change(l List, link Link) Link {
	link.By = i.Key()
	all := link.Keep == nil
	for _, other := range l.Links {
		if other.By == link.Remove && (all || other.Remove != "") {
			link.Keep = append(link.Keep, other.ID(l.Person))
		}
	}
	link.write()
	link.Sig = i.SignRaw(link.signed(l.Person))
	return link
}

// List is what counts of a person's links, in the order we heard of them. If two devices
// remove each other, that order decides: once one is out, what it says about the other
// doesn't count any more. Any other rule would let a thief win with the right device, also
// long after it was removed. A date proves nothing, because the thief can choose it.
// Friends can hear of the two in different orders, so something that they share has to
// settle it, see Settle.
type List struct {
	Person string   `json:"person"`
	Links  []Link   `json:"links,omitempty"`
	named  []string // see Settle
	ever   []string // see Makers
}

// MaxDevices is how many devices a person can have at once. Only our own app sees to that. In
// other apps the first ones count, where it matters.
const MaxDevices = 10

// MaxAdds and MaxRemovals are how many links of each kind we look at of one device. Not each of its
// removals has to count, so there is room for more of them than can. If there are still more, those
// count that we heard first, and those that whoever removed the device says stay.
const (
	MaxAdds     = maxAdded + maxWords
	MaxRemovals = 4 * maxRemoved
)

// maxTurns is how often a link can join a list that it was taken away from in between. In a row in which
// each device removed the one before, everything can come and go once for every two of them. maxAgain is how
// often all links can do that together, and how often those can try again that took away what they stand on.
const (
	maxTurns = (maxAdded+maxWords)/2 + 2
	maxAgain = 2000
)

// maxAdded is how many devices a person can ever have, maxWords how often they can use their
// words, maxRemoved how many devices each can remove, and maxLink how long a link can be. So
// nobody can fill up everyone else's app. The words and a device don't share theirs with others,
// or a thief could stay by using it up.
const (
	maxAdded   = 50
	maxWords   = 10
	maxRemoved = 20
	maxLink    = 2 << 10
)

// Settled is how long a device has to be on the list before it can remove others. So whoever
// talks someone into adding his device can't throw out theirs before they notice. He could give
// a removal a later date, so it doesn't count before our own clock is there.
var Settled = 24 * time.Hour

// MaxAhead is how far someone's clock may be ahead of ours.
const MaxAhead = 24 * time.Hour

// now is a little ahead, as clocks differ.
func now() int64 { return time.Now().Add(10 * time.Minute).UnixMilli() }

// Settle makes a list from all the links that we know, in the order we heard of them. But
// those that ids names come first, in that order, and nothing can undo a removal among them.
// Whoever goes by the same ids ends up with the same list, whatever else they heard and when.
func Settle(person string, ids []string, links []Link) List {
	known := map[string][]Link{} // more than one if we heard it often, or if someone spoiled it
	for _, link := range links {
		id := link.ID(person)
		known[id] = append(known[id], link)
	}
	var first []Link
	for _, id := range ids {
		first = append(first, known[id]...)
		delete(known, id) // once is enough, and a key can name it thousands of times
	}
	// Whoever chose the ids can't name what a stranger said: it takes someone who was there once.
	list, ever := List{Person: person}, List{Person: person}
	ever.Merge(slices.DeleteFunc(slices.Concat(first, links), func(link Link) bool { return link.Add == "" }))
	joined := ever.joined()
	list.ever = slices.Sorted(maps.Keys(joined))
	first = slices.DeleteFunc(first, func(link Link) bool { return !link.settled(joined) })
	list.named = List{Person: person, Links: first}.IDs()
	list.Merge(first)
	list.Merge(links)
	return list
}

// Makers returns the devices whose links it takes to make a list again, see Settle. Those of others
// can't count.
func (l List) Makers() []string {
	on, out := l.Devices()
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat([]string{l.Person}, l.ever, on, slices.Collect(maps.Keys(out))))))
}

// Kept names what stays of the devices that someone removed, see Link.Keep.
func (l List) Kept() (ids []string) {
	for _, link := range l.Links {
		ids = append(ids, link.Keep...)
	}
	return ids
}

// Valid returns the links of a list that say one thing and are from who they say, each once. To check
// that takes long, so it takes those that we have stored from there. News are the others.
func (l List) Valid(stored []Link) (all, news List) {
	have, seen := map[string]Link{}, map[string]bool{}
	for _, link := range stored {
		have[link.ID(l.Person)] = link
	}
	all, news = List{Person: l.Person}, List{Person: l.Person}
	for _, link := range l.Links {
		id := link.ID(l.Person)
		ours, known := have[id]
		if known {
			link = ours
		}
		if seen[id] || !link.sure && !link.valid(l.Person) {
			continue
		}
		seen[id], link.sure = true, true
		if all.Links = append(all.Links, link); !known {
			news.Links = append(news.Links, link)
		}
	}
	return all, news
}

// Stored marks links that were valid when we stored them, so that nobody checks them again.
func Stored(links []Link) []Link {
	for i := range links {
		links[i].sure = true
	}
	return links
}

// IDs names the links of a list, for Settle and Link.Keep.
func (l List) IDs() []string {
	ids := []string{} // not nil, see Change
	for _, link := range l.Links {
		ids = append(ids, link.ID(l.Person))
	}
	return ids
}

// Merge takes over the links that count, and tells whether there were any new ones. A later
// one can make an earlier one count, so it takes several rounds. What was taken away again and
// again stays out, as then devices remove each other in a ring, and any end is as good as another.
func (l *List) Merge(more []Link) (news bool) {
	x := l.index()
	left := slices.Repeat([]int{maxTurns}, len(more)) // how often each can still join
	undone := make([]bool, len(more))                 // whether it took away what it stands on, the last time it tried
	rest, tries := maxAgain, maxAgain
	for again := true; again; {
		again = false
		rest = max(0, rest-len(more)/50) // to look at all of them takes time, too
		for i := range more {
			link := &more[i]
			if left[i] == 0 || left[i] < maxTurns && rest == 0 || undone[i] && tries == 0 || !x.fits(link) || !x.counts(link) {
				continue
			}
			if undone[i] {
				tries--
			}
			if undone[i] = x.undoes(link); undone[i] {
				continue
			}
			if left[i] == maxTurns && !link.sure && !link.valid(l.Person) { // which takes long, so it's the last thing
				left[i] = 0
				continue
			}
			before := x.links
			if x.add(link); x.voids(link) {
				x.settle()
			}
			if undone[i] = !x.have[x.id(link)]; undone[i] {
				x = x.with(before)
				continue
			}
			if left[i] < maxTurns {
				rest--
			}
			left[i]--
			again, news = true, true
		}
	}
	if news {
		l.Links = nil
		for _, link := range x.links {
			l.Links = append(l.Links, *link)
		}
	}
	return news
}

// index is a list with what it takes to tell quickly whether a link counts.
type index struct {
	person       string
	links        []*Link           // in the order of the list
	ids          map[string]string // of links, by what was signed
	named, have  map[string]bool   // by id
	adds         []Link
	by, out      map[string][]*Link // what each device made, and what removes it
	removed      map[string]int     // how many each did
	joined       map[string]place
	added, words int
}

func (l List) index() *index {
	x := &index{person: l.Person, ids: map[string]string{}, named: map[string]bool{}}
	for _, id := range l.named {
		x.named[id] = true
	}
	var links []*Link
	for _, link := range l.Links {
		links = append(links, &link)
	}
	return x.with(links)
}

// with is the index of other links of the same person.
func (x *index) with(links []*Link) *index {
	x = &index{person: x.person, ids: x.ids, named: x.named, have: map[string]bool{},
		by: map[string][]*Link{}, out: map[string][]*Link{}, removed: map[string]int{}}
	x.joined = List{Person: x.person}.joined()
	x.add(links...)
	return x
}

func (x *index) add(links ...*Link) {
	before := len(x.adds)
	for _, link := range links {
		x.links = append(x.links, link)
		x.have[x.id(link)] = true
		x.by[link.By] = append(x.by[link.By], link)
		x.count(link, 1)
		if link.Add != "" {
			x.adds = append(x.adds, *link)
		} else {
			x.out[link.Remove] = append(x.out[link.Remove], link)
		}
	}
	if len(x.adds) != before {
		x.joined = List{Person: x.person, Links: x.adds}.joined()
	}
}

func (x *index) count(link *Link, n int) {
	if link.Words != nil {
		x.words += n
	} else if link.Add != "" {
		x.added += n
	} else {
		x.removed[link.By] += n
	}
}

func (x *index) id(link *Link) string {
	id := x.ids[string(link.body)]
	if id == "" {
		id = link.ID(x.person)
		x.ids[string(link.body)] = id
	}
	return id
}

// fits tells whether a link is a new one, and there is room for it.
func (x *index) fits(link *Link) bool {
	if x.have[x.id(link)] {
		return false
	}
	if link.Words != nil {
		return x.words < maxWords
	}
	return link.Add != "" && x.added < maxAdded || link.Remove != "" && x.removed[link.By] < maxRemoved
}

// place is how a device got on the list, and when: with what the words said last about it, or
// else with the first link that added it. since is when the words were last used that it goes
// back to.
type place struct {
	Link
	since int64
}

// joined has the places of all devices. None joined before the one that added it. There has to be a
// way from the words or from the first one, as devices could also add each other. An id that comes
// from words is no device, even if someone could sign with it one day: that takes a quantum computer.
func (l List) joined() map[string]place {
	out := map[string]place{}
	for _, link := range l.Links {
		if link.Words != nil && link.At >= out[link.Add].At {
			out[link.Add] = place{link, link.At}
		}
	}
	if len(out) == 0 {
		out[l.Person] = place{}
	}
	for again := true; again; {
		again = false
		for _, link := range l.Links {
			by, known := out[link.By]
			if link.Add == "" || link.Words != nil || !known {
				continue
			}
			link.At = max(link.At, by.At)
			before, twice := out[link.Add]
			after := place{before.Link, max(before.since, by.since)}
			if !twice || before.Words == nil && link.At < before.At {
				after.Link = link
			} else if after.since == before.since {
				continue
			}
			out[link.Add], again = after, true
		}
	}
	return out
}

// Added is how a device got on the list, see place. So nobody can say that two added each other.
func (l List) Added(device string) Link { return l.joined()[device].Link }

// Replaced tells whether a device was removed by one that goes back to a later use of the words. A
// device from before can't claim that it does, see place.
func (l List) Replaced(device string) bool {
	joined := l.joined()
	return slices.ContainsFunc(l.Links, func(link Link) bool {
		return link.Remove == device && joined[link.By].since > joined[device].since
	})
}

// counts tells whether a link was made by a device on the list, before that was removed. A
// removal that Settle goes by stands even if its maker is gone since, as long as nobody else
// removed the same one. Otherwise devices could undo each other's links in a ring, and every
// new key would call for the next.
func (x *index) counts(link *Link) bool {
	if link.Words != nil {
		return true
	}
	other := func(other *Link) bool { return !bytes.Equal(other.body, link.body) }
	if x.stands(link) {
		_, known := x.joined[link.By]
		return known || !slices.ContainsFunc(x.out[link.Remove], other)
	}
	return link.settled(x.joined) && !slices.ContainsFunc(x.out[link.By], func(out *Link) bool {
		return other(out) && !slices.Contains(out.Keep, x.id(link))
	})
}

func (x *index) stands(link *Link) bool {
	_, there := x.joined[link.Remove]
	return there && len(x.named) > 0 && x.named[x.id(link)]
}

// KnownBy is by when a link that counts was there for sure. If a device on the list made it, that is
// its date. One that is out could choose any, so it goes by whoever removed it, as they knew of the
// link. And a device that leaves by itself could have done so just now.
func (l List) KnownBy(link Link) int64 {
	at := link.At
	for range l.Links { // or it's a ring, see counts
		out := slices.IndexFunc(l.Links, func(other Link) bool { return other.Remove == link.By })
		if out < 0 {
			return at
		} else if link = l.Links[out]; link.By == link.Remove {
			break
		}
		at = max(at, link.At)
	}
	return math.MaxInt64
}

// voids tells whether a link takes away others. Most don't, and to look at all of them again
// takes long.
func (x *index) voids(link *Link) bool {
	return link.Words != nil || link.Remove != "" && slices.ContainsFunc(x.by[link.Remove], func(other *Link) bool {
		return !slices.Contains(link.Keep, x.id(other))
	})
}

// undoes tells whether a removal takes away what it stands on, without looking at all of them.
func (x *index) undoes(link *Link) bool {
	gone := func(other Link) bool {
		return other.By == link.Remove && other.Words == nil && !slices.Contains(link.Keep, x.id(&other))
	}
	if link.Remove == "" || x.stands(link) || !slices.ContainsFunc(x.adds, gone) {
		return false
	}
	return !link.settled(List{Person: x.person, Links: slices.DeleteFunc(slices.Clone(x.adds), gone)}.joined())
}

// settle drops the links that don't count any more after a removal.
func (x *index) settle() {
	for {
		var out map[*Link]bool
		for _, link := range x.links {
			if !x.counts(link) {
				if out == nil {
					out = map[*Link]bool{}
				}
				out[link] = true
			}
		}
		if out == nil {
			return
		}
		x.drop(out)
	}
}

func (x *index) drop(out map[*Link]bool) {
	gone := func(link *Link) bool { return out[link] }
	var left []*Link // the list before may still be needed
	for _, link := range x.links {
		if !out[link] {
			left = append(left, link)
		}
	}
	x.links = left
	for link := range out {
		delete(x.have, x.id(link))
		x.count(link, -1)
		x.by[link.By] = slices.DeleteFunc(x.by[link.By], gone)
		if link.Remove != "" {
			x.out[link.Remove] = slices.DeleteFunc(x.out[link.Remove], gone)
		}
	}
	before := len(x.adds)
	x.adds = slices.DeleteFunc(x.adds, func(link Link) bool { return !x.have[x.id(&link)] })
	if len(x.adds) != before {
		x.joined = List{Person: x.person, Links: x.adds}.joined()
	}
}

// Early returns the links of what we hear that say that a new device removed another. That may only count
// tomorrow, so they have to come again. So does a removal that is dated more than a day ahead, or a stolen
// device could say that it leaves in ten years, and count until then.
func (l List) Early(heard List) List {
	l.Merge(heard.Links)
	joined := l.joined()
	return List{Person: l.Person, Links: slices.DeleteFunc(slices.Clone(heard.Links), func(link Link) bool {
		ahead := link.At - now()
		return (ahead <= 0 || link.settled(joined)) && (link.Remove == "" || ahead <= MaxAhead.Milliseconds())
	})}
}

// Devices returns the devices on the list, those first that we heard of first, and those that
// aren't on it any more with the date until which they count. Removing one that was never there
// says nothing about it: it may be someone else's.
func (l List) Devices() (on []string, out map[string]int64) {
	out = map[string]int64{}
	if !slices.ContainsFunc(l.Links, func(link Link) bool { return link.Words != nil }) {
		on = append(on, l.Person)
	}
	for _, link := range l.Links {
		if link.Add != "" && !slices.Contains(on, link.Add) {
			on = append(on, link.Add)
		}
	}
	for _, link := range l.Links {
		if at, twice := out[link.Remove]; slices.Contains(on, link.Remove) && (!twice || link.At < at) {
			out[link.Remove] = link.At
		}
	}
	return slices.DeleteFunc(on, func(key string) bool { _, removed := out[key]; return removed }), out
}

// Sure tells whether a device belongs here because of the links that Settle was told to go by.
func (l List) Sure(device string) bool {
	return slices.ContainsFunc(l.Links, func(link Link) bool {
		return (link.Add == device || l.Person == device) && slices.Contains(l.named, link.ID(l.Person))
	})
}

// Proof is the part of a list that shows that devices belong to the person.
func (l List) Proof(devices ...string) List {
	out := List{Person: l.Person}
	for i := 0; i < len(devices); i++ {
		if slices.Contains(devices[:i], devices[i]) {
			continue
		}
		for _, link := range l.Links {
			if link.Add == devices[i] {
				out.Links, devices = append(out.Links, link), append(devices, link.By)
			}
		}
	}
	return out
}

// Shown is the part of a list that goes along with what these devices made. It has every
// removal, as whoever gets it may only have heard of a stolen device.
func (l List) Shown(devices ...string) List {
	var out []Link
	for _, link := range l.Links {
		if link.Remove != "" {
			devices, out = append(devices, link.By), append(out, link)
		}
	}
	shown := l.Proof(devices...)
	shown.Links = append(shown.Links, out...)
	return shown
}
