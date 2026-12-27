package identity

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"
)

// A person is a list of devices, each with a key of its own. Their id is the key of the
// first, and stays that for good, also when that device is gone.
//
// Any device on the list can add others and remove them, and there is nobody else to ask
// who belongs to a person. So the changes prove themselves: each is signed by a device
// that was on the list. They can come in any order and from anyone. Everyone has to come
// to the same list, so changing what counts here takes an update for all apps at once.

// Link is one change to a person's list. All of it but Sig is signed, as JSON, and that is
// kept as it came. So later versions can add something to it.
type Link struct {
	By  string `json:"by"` // the device that made it
	At  int64  `json:"at"`
	Add string `json:"add,omitempty"` // a device that joins
	Yes []byte `json:"yes,omitempty"` // from that one, see Join
	// Remove is a device that is out. What it writes after At doesn't count. Of its own
	// links only those do that By knew: Keep has their ids.
	Remove string   `json:"remove,omitempty"`
	Keep   []string `json:"keep,omitempty"`
	Sig    []byte   `json:"-"`
	body   []byte
}

type signedLink struct {
	Body []byte `json:"b"`
	Sig  []byte `json:"s"`
}

func (l Link) MarshalJSON() ([]byte, error) { return json.Marshal(signedLink{l.body, l.Sig}) }

func (l *Link) UnmarshalJSON(data []byte) error {
	type plain Link // without these methods
	var s signedLink
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	l.body, l.Sig = s.Body, s.Sig
	return json.Unmarshal(s.Body, (*plain)(l))
}

const (
	linkContext = "sept-link-v1"
	joinContext = "sept-join-v1"
)

// ID names a link by what was signed.
func (l Link) ID(person string) string {
	sum := sha256.Sum256(frame(linkContext, [][]byte{[]byte(person), l.body}))
	return base64.RawURLEncoding.EncodeToString(sum[:16])
}

// valid tells whether a link says one thing, and is from who it says. The first device can't be
// added again, or it would count as a new one.
func (l Link) valid(person string) bool {
	return (l.Add == "") != (l.Remove == "") && l.At >= 0 && len(l.body) <= maxLink &&
		Verify(l.By, linkContext, l.Sig, []byte(person), l.body) &&
		(l.Add == "" || l.Add != person && Verify(l.Add, joinContext, l.Yes, []byte(person)))
}

// settled tells whether who made a link was on the list, and for long enough if it removes
// another device, see Settled.
func (l Link) settled(joined map[string]Link) bool {
	by, known := joined[l.By]
	return known && (l.Remove == "" || l.Remove == l.By || min(l.At, now())-by.At >= Settled.Milliseconds())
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
	type plain Link
	link.body, _ = json.Marshal(plain(link)) // strings and numbers always marshal
	link.Sig = i.Sign(linkContext, []byte(l.Person), link.body)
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
}

// MaxDevices is how many devices a person can have at once. Only our own app sees to that. In
// other apps the first ones count, where it matters.
const MaxDevices = 10

// maxAdded is how many devices a person can ever have, maxRemoved how many of them each can
// remove, and maxLink how long a link can be. So nobody can fill up everyone else's app. A
// device doesn't share the second with others, or a thief could stay by using it up.
const (
	maxAdded   = 50
	maxRemoved = 20
	maxLink    = 2 << 10
)

// Settled is how long a device has to be on the list before it can remove others. So whoever
// talks someone into adding his device can't throw out theirs before they notice. He could give
// a removal a later date, so it doesn't count before our own clock is there.
var Settled = 24 * time.Hour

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
	}
	// Whoever chose the ids can't name what a stranger said: it takes someone who was there once.
	list, ever := List{Person: person}, List{Person: person}
	ever.Merge(slices.DeleteFunc(slices.Concat(first, links), func(link Link) bool { return link.Add == "" }))
	joined := ever.joined()
	first = slices.DeleteFunc(first, func(link Link) bool { return !link.settled(joined) })
	list.named = List{Person: person, Links: first}.IDs()
	list.Merge(first)
	list.Merge(links)
	return list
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
// one can make an earlier one count, so it takes several rounds. With more than there are
// links, devices remove each other in a ring, and any end is as good as another.
func (l *List) Merge(more []Link) (news bool) {
	joined := l.joined()
	for range more {
		again := false
		for _, link := range more {
			if !l.fits(link) || !l.counts(link, joined) || !link.valid(l.Person) {
				continue
			}
			before := l.Links
			l.Links = append(slices.Clone(before), link)
			if l.voids(link) {
				l.settle()
			}
			if !l.fits(link) {
				again, news = true, true
			} else {
				l.Links = before // it took away what it stands on
			}
			joined = l.joined()
		}
		if !again {
			break
		}
	}
	return news
}

// fits tells whether a link is a new one, and there is room for it.
func (l List) fits(link Link) bool {
	added, removed := 0, 0
	for _, other := range l.Links {
		if bytes.Equal(other.body, link.body) {
			return false
		}
		if other.Add != "" {
			added++
		} else if other.By == link.By {
			removed++
		}
	}
	return link.Add != "" && added < maxAdded || link.Remove != "" && removed < maxRemoved
}

// joined has how each device got on the list, and when. That isn't before the one that added
// it. There has to be a way from the first one, as devices could also add each other.
func (l List) joined() map[string]Link {
	out := map[string]Link{l.Person: {}}
	for again := true; again; {
		again = false
		for _, link := range l.Links {
			by, known := out[link.By]
			if link.Add == "" || !known {
				continue
			}
			link.At = max(link.At, by.At)
			if before, twice := out[link.Add]; !twice || link.At < before.At {
				out[link.Add], again = link, true
			}
		}
	}
	return out
}

// counts tells whether a link was made by a device on the list, before that was removed. A
// removal that Settle goes by stands even if its maker is gone since, as long as nobody else
// removed the same one. Otherwise devices could undo each other's links in a ring, and every
// new key would call for the next.
func (l List) counts(link Link, joined map[string]Link) bool {
	id := link.ID(l.Person)
	_, known := joined[link.By]
	_, stands := joined[link.Remove]
	stands = stands && slices.Contains(l.named, id)
	for _, other := range l.Links {
		if bytes.Equal(other.body, link.body) {
			continue
		}
		if stands && !known && other.Remove == link.Remove || !stands && other.Remove == link.By && !slices.Contains(other.Keep, id) {
			return false
		}
	}
	return stands || link.settled(joined)
}

// voids tells whether a link takes away others. Most don't, and to look at all of them again
// takes long.
func (l List) voids(link Link) bool {
	return link.Remove != "" && slices.ContainsFunc(l.Links, func(other Link) bool {
		return other.By == link.Remove && !slices.Contains(link.Keep, other.ID(l.Person))
	})
}

// settle drops the links that don't count any more after a removal.
func (l *List) settle() {
	for before := -1; before != len(l.Links); {
		before = len(l.Links)
		joined := l.joined()
		l.Links = slices.DeleteFunc(slices.Clone(l.Links), func(link Link) bool { return !l.counts(link, joined) })
	}
}

// Early tells whether what we hear says that a new device removed another. That may only count
// tomorrow, so it has to come again.
func (l List) Early(heard List) bool {
	l.Merge(heard.Links)
	joined := l.joined()
	return slices.ContainsFunc(heard.Links, func(link Link) bool { return link.At > now() && !link.settled(joined) })
}

// Devices returns the devices on the list, those first that we heard of first, and those that
// aren't on it any more with the date until which they count. Removing one that was never there
// says nothing about it: it may be someone else's.
func (l List) Devices() (on []string, out map[string]int64) {
	on, out = []string{l.Person}, map[string]int64{}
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
	out, joined := List{Person: l.Person}, l.joined()
	for _, device := range devices {
		for link := joined[device]; link.Add != ""; link = joined[link.By] {
			out.Links = append(out.Links, link)
			delete(joined, link.Add)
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
