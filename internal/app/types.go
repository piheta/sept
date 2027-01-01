package app

import "github.com/piheta/sept/internal/store"

// These types are the JSON the UI works with. frontend/src/lib/types.ts
// describes the same shapes.

// Profile is what people show of themselves, empty where they set nothing.
// Picture and Background are ids for ServeHTTP.
type Profile struct {
	Picture    string `json:"picture"`
	Background string `json:"background"`
	About      string `json:"about"`
}

type Me struct {
	Key     string  `json:"key"`
	Device  string  `json:"device"` // the key of this one, the same if it's the first
	Name    string  `json:"name"`
	Profile Profile `json:"profile"`
	// Devices are all of ours. Removed means that another one removed this one.
	Devices []Device `json:"devices"`
	Removed bool     `json:"removed"`
}

// Device is one of ours. By is the one that added it, or our id if our words did, or "" for the
// first one.
type Device struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	By   string `json:"by"`
}

type Channel struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Write    []string `json:"write"` // the roles that can, or nil for everyone
	Unread   int      `json:"unread"`
	Mentions int      `json:"mentions"`
}

// Role is one that a server has, see store.Role.
type Role struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Colour string   `json:"colour"`
	Can    []string `json:"can"`
}

type Member struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Profile Profile  `json:"profile"`
	Online  bool     `json:"online"`
	Owner   bool     `json:"owner"`
	Roles   []string `json:"roles"`
}

type Share struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type Participant struct {
	Session  string  `json:"session"`
	Key      string  `json:"key"`
	Device   string  `json:"device"`
	Muted    bool    `json:"muted"`
	Deafened bool    `json:"deafened"`
	View     string  `json:"view"` // the camera they show large, "all", or ""
	Most     string  `json:"most"` // the sharpest camera that their line takes, or "" for any
	Shares   []Share `json:"shares"`
}

type Call struct {
	Channel      string        `json:"channel"`
	Participants []Participant `json:"participants"`
}

// Plan is something that people do together, see store.Plan.
type Plan struct {
	ID      string   `json:"id"`
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Start   string   `json:"start"`
	End     string   `json:"end"`
	Channel string   `json:"channel"`
	Going   []string `json:"going"`
}

type Server struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Peer is the other person of a private chat, and empty for a server. Request
	// means they started it and we haven't answered. Asks is the node they use for
	// it, if we don't and haven't accepted that, and Latest is when its newest
	// message was sent.
	Peer    string `json:"peer"`
	Request bool   `json:"request"`
	Asks    string `json:"asks"`
	Latest  int64  `json:"latest"`
	Node    string `json:"node"`
	// Icon and Background are ids of the server's pictures, as in a Profile, or empty. Since is
	// when it was made, or 0 if we can't tell yet.
	Icon       string `json:"icon"`
	Background string `json:"background"`
	About      string `json:"about"`
	Since      int64  `json:"since"`
	// Plans are those to come, and Pinned the messages that someone pinned.
	Plans    []Plan    `json:"plans"`
	Pinned   []Message `json:"pinned"`
	Owner    bool      `json:"owner"`
	Online   bool      `json:"online"`
	Refused  string    `json:"refused"` // why the node doesn't let us in, or ""
	Channels []Channel `json:"channels"`
	Roles    []Role    `json:"roles"`
	Members  []Member  `json:"members"`
	Calls    []Call    `json:"calls"`
	// Removed is who the owner removed. Out says why we aren't in the server any more:
	// "removed" if that was us, or "key" if it has a new one that we got no copy of.
	Removed []Member `json:"removed"`
	Out     string   `json:"out"`
}

// Invite is a link into a server. Others tells whether some that this device made before still work.
type Invite struct {
	Link   string `json:"link"`
	Others bool   `json:"others"`
}

// InviteCard is what a chat shows of an invite, see ReadInvite. Until we asked the node that the
// invite waits on, that's only where it is.
type InviteCard struct {
	Node string `json:"node"` // the server's, without its access token
	ID   string `json:"id"`   // the server's as well, or ""
	Name string `json:"name"`
	Icon string `json:"icon"` // a JPEG as a data URL, or ""
	// Problem is "ended" if it doesn't work any more, and "away" if the node can't be reached.
	Problem string `json:"problem"`
}

type State struct {
	Me      *Me      `json:"me"`
	Servers []Server `json:"servers"`
	// Nodes are our own, without access tokens and the preferred one first.
	// Official are the public ones, unless we added them as ours. OnlyOwn keeps
	// new servers off those.
	Nodes    []string `json:"nodes"`
	Official []string `json:"official"`
	OnlyOwn  bool     `json:"onlyOwn"`
}

type Reaction struct {
	Emote string   `json:"emote"`
	Keys  []string `json:"keys"`
}

type Quote struct {
	ID   string `json:"id"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Text string `json:"text"`
}

type File struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type Message struct {
	ID        string     `json:"id"`
	Channel   string     `json:"channel"`
	Key       string     `json:"key"`
	Name      string     `json:"name"`
	SentAt    int64      `json:"sentAt"`
	From      int64      `json:"from"`
	Edited    int64      `json:"edited"`
	Pending   bool       `json:"pending"`
	Text      string     `json:"text"`
	Reply     *Quote     `json:"reply"`
	Reactions []Reaction `json:"reactions"`
	Files     []File     `json:"files"`
}

func describe(in []store.Message) []Message {
	out := make([]Message, len(in))
	for i, m := range in {
		out[i] = Message{
			ID: m.ID, Channel: m.Channel, Key: m.Key, Name: m.Name, SentAt: m.SentAt, From: m.From,
			Edited: m.Edited, Pending: m.Pending, Text: m.Text, Reactions: make([]Reaction, len(m.Reactions)),
			Files: make([]File, len(m.Files)),
		}
		if m.Reply != nil {
			out[i].Reply = &Quote{ID: m.Reply.ID, Key: m.Reply.Key, Name: m.Reply.Name, Text: m.Reply.Text}
		}
		for j, r := range m.Reactions {
			out[i].Reactions[j] = Reaction(r)
		}
		for j, f := range m.Files {
			out[i].Files[j] = File{ID: f.ID(), Name: f.Name, Type: f.Type, Size: f.Size, Width: f.Width, Height: f.Height}
		}
	}
	return out
}

// Events sent to the UI.
const (
	EventState    = "state"
	EventMessages = "messages"
	EventNotify   = "notify"
	EventTyping   = "typing"
	EventCall     = "call"
	EventStill    = "still"
	EventFile     = "file"
	EventLink     = "link"
)

type MessagesEvent struct {
	Server  string `json:"server"`
	Channel string `json:"channel"`
}

// NotifyEvent is about a new message, or without a Channel about a new plan, whose name is the Text.
type NotifyEvent struct {
	Server  string `json:"server"`
	Channel string `json:"channel"`
	Name    string `json:"name"`
	Text    string `json:"text"`
	Mention bool   `json:"mention"`
	// Chat is a private chat, and Request one that we haven't answered yet.
	Chat    bool `json:"chat"`
	Request bool `json:"request"`
}

type TypingEvent struct {
	Server  string `json:"server"`
	Channel string `json:"channel"`
	Key     string `json:"key"`
}

// StillEvent brings the picture of a screen that LookAt asked for, a JPEG, and when it was made.
type StillEvent struct {
	Server  string `json:"server"`
	Screen  string `json:"screen"`
	Picture []byte `json:"picture"`
	At      int64  `json:"at"`
}

// FileEvent tells how many bytes of a file have been fetched so far.
type FileEvent struct {
	ID   string `json:"id"`
	Done int64  `json:"done"`
}

// LinkEvent is about adding a device, see link.go. Asks is what someone has to agree to: the name
// of the new device, or on that one the name of who it becomes. In the end it's Done, or there
// is a Reason why not.
type LinkEvent struct {
	Asks   string `json:"asks"`
	Done   bool   `json:"done"`
	Reason string `json:"reason"`
}

// CallEvent drives the WebRTC side of a call, which lives in the webview.
// Type is "joined", "failed", "offer", "answer" or "slow", which come from the node,
// "lost" if that is gone or the server isn't there any more, or "ended" if we aren't
// in the server any more. Share and Turn are about what is too much for our line, see
// proto.CallSlow.
type CallEvent struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
	SDP    string `json:"sdp"`
	Share  string `json:"share"`
	Turn   bool   `json:"turn"`
}
