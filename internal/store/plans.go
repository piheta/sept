package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// A plan is a message in a channel of its own, which no list of channels has. So everyone can
// make one, whoever did can change it or take it back, and people say that they are coming with
// a reaction.
const (
	PlanChannel = "plans"
	Going       = "going"
)

// Plan is something that people do together. The text of its message is this in JSON.
type Plan struct {
	ID   string `json:"-"`
	Key  string `json:"-"` // whoever made it
	Name string `json:"name"`
	// Start is a day, as 2027-01-16, or a moment, as in RFC 3339. So a trip is on the same days
	// everywhere, and a call is at the same time. End is the last day, if there are several.
	Start string `json:"start"`
	End   string `json:"end,omitempty"`
	// Channel is the voice channel that it's in, if it's in one.
	Channel string `json:"channel,omitempty"`
	// Going are those who are coming, whoever said so first comes first.
	Going []string `json:"-"`
}

// begins returns when a plan starts, which for a whole day is at midnight, and the first day.
func (p Plan) begins() (start time.Time, first string, err error) {
	if start, err = time.Parse(time.RFC3339, p.Start); err != nil {
		start, err = time.ParseInLocation(time.DateOnly, p.Start, time.Local)
	}
	start = start.Local()
	return start, start.Format(time.DateOnly), err
}

// Text returns what the message of a plan says.
func (p Plan) Text() (string, error) {
	name, err := CleanName(p.Name)
	if err != nil {
		return "", err
	}
	_, first, err := p.begins()
	if err != nil {
		return "", errors.New("pick a day")
	}
	if p.End != "" && p.End < first {
		return "", errors.New("the last day is before the first")
	}
	p.Name = name
	text, err := json.Marshal(p)
	return string(text), err
}

// ReadPlan reads the text of a message that is one. What it says may be from a later version, or
// nonsense.
func ReadPlan(text string) (p Plan, err error) {
	err = json.Unmarshal([]byte(text), &p)
	_, _, err2 := p.begins()
	if _, bad := time.Parse(time.DateOnly, p.End); bad != nil {
		p.End = ""
	}
	return p, cmp.Or(err, err2, validName(p.Name))
}

// Plans returns those that aren't over, the next one first. They stay for the whole last day.
func (s *Store) Plans(server string) ([]Plan, error) {
	messages, err := s.Messages(server, PlanChannel, "", 500)
	if err != nil {
		return nil, err
	}
	today := time.Now().Format(time.DateOnly)
	var out []Plan
	for _, m := range messages {
		p, err := ReadPlan(m.Text)
		if err != nil {
			continue
		}
		_, first, _ := p.begins()
		if max(first, p.End) < today {
			continue
		}
		if p.End <= first { // it is over sooner where we are
			p.End = ""
		}
		p.ID, p.Key, p.Going = m.ID, m.Key, []string{}
		for _, r := range m.Reactions {
			if r.Emote == Going {
				p.Going = r.Keys
			}
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b Plan) int {
		first, _, _ := a.begins()
		second, _, _ := b.begins()
		return first.Compare(second)
	})
	return out, nil
}
