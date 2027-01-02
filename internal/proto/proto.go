// Package proto defines the JSON frames exchanged between an app and a node
// over a single WebSocket.
//
// A node only ever sees opaque room ids and sealed payloads. Anything a node
// could misuse if it were malicious is encrypted or signed one layer up.
package proto

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
)

// DefaultPort is where nodes listen: HTTP/WebSocket on TCP, media on UDP.
const DefaultPort = 7378

// Version goes up when there is something new to know about the other side, and Oldest
// when what is older can't keep up any more. Apps and nodes both turn that away, so
// raising it takes an update for everyone.
//
//	1: servers can get a new key
//	2: people have several devices
//	3: voices carry a copy of older sound, which is noise to older apps
//	3: servers have roles
//	4: nodes tell an app what is too much for its line
//	4: what counts of a list of devices has limits
const (
	Version = 4
	Oldest  = 4
)

// TooOld is the code that a node closes the connection to an app with that is.
const TooOld = 4000

// MaxFrame is the largest WebSocket message either side accepts.
const MaxFrame = 1 << 20

// MaxPayload is the largest sealed payload a node relays. It leaves room for
// base64 and for other payloads next to it in a Backlog frame.
const MaxPayload = 512 << 10

// MaxPiece is the largest sealed piece of a file a node stores. Reverse proxies
// commonly turn down anything larger.
//
// Files don't go through the WebSocket, where they would hold up everything
// else, but are put at, fetched from and deleted from /files/{room}/{piece} on
// the same port. Pieces are named after their contents, see PieceID.
const MaxPiece = 1 << 20

func PieceID(sealed []byte) string {
	sum := sha256.Sum256(sealed)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type Frame struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// Frames sent by the node.
const (
	THello   = "hello"
	TReady   = "ready"
	TBacklog = "backlog"
	TMembers = "members"
	TMessage = "message"
	TAck     = "ack"
	TCalls   = "calls"
	TJoined  = "call-joined"
	TFailed  = "call-failed"
	TSlow    = "call-slow"
)

// Frames sent by the app.
const (
	TAuth      = "auth"
	TJoin      = "join"
	TLeave     = "leave"
	TSend      = "send"
	TCallJoin  = "call-join"
	TCallLeave = "call-leave"
	TPublish   = "publish"
	TUnpublish = "unpublish"
	TWatch     = "watch"
	TStatus    = "status"
)

// TRTC carries SDP in both directions, TBox what is in a box, and TStill a picture.
const (
	TRTC   = "rtc"
	TBox   = "box"
	TStill = "still"
)

type Hello struct {
	Nonce []byte `json:"nonce"`
}

type Auth struct {
	Version int    `json:"version"`
	Key     string `json:"key"`
	// Host is the address the app thinks it is connected to.
	Host string `json:"host"`
	// Instance is random per connection that should stay open. When an app
	// reconnects, it replaces its own previous session and nobody else's.
	Instance string `json:"instance"`
	Sig      []byte `json:"sig"`
}

// AuthMessage is what an app signs to prove it owns its key. The host is in it
// so that a malicious node can't pass the login on to another node, which only
// works if nodes check that the host is their own.
func AuthMessage(host string, nonce []byte) []byte {
	return append([]byte("sept-auth-v1\x00"+host+"\x00"), nonce...)
}

const NonceSize = ed25519.SeedSize

type Ready struct {
	Version int    `json:"version"`
	Session string `json:"session"`
	// Storage identifies the node's database. Positions in it mean nothing in
	// another one.
	Storage string `json:"storage"`
	// Files gives access to the files of the rooms this session is in, for as
	// long as it lasts.
	Files string `json:"files"`
}

// Join enters a room. Since is the position of the last stored payload the app
// has seen; everything newer is replayed as backlog.
type Join struct {
	Room    string `json:"room"`
	Profile []byte `json:"profile"`
	Since   int64  `json:"since"`
}

type Leave struct {
	Room string `json:"room"`
}

type Stored struct {
	N    int64  `json:"n"`
	Data []byte `json:"data"`
}

type Backlog struct {
	Room  string   `json:"room"`
	Items []Stored `json:"items"`
	// Done means the app has caught up with everything stored, and N is the position it's at then.
	Done bool  `json:"done,omitempty"`
	N    int64 `json:"n,omitempty"`
	// Gone means that something newer than Since may not be there any more.
	Gone bool `json:"gone,omitempty"`
}

type Member struct {
	Session string `json:"session"`
	Key     string `json:"key"`
	Profile []byte `json:"profile"`
}

type Members struct {
	Room    string   `json:"room"`
	Members []Member `json:"members"`
}

// Send relays a sealed payload to a room, or to one session when To is set.
// With Keep the node also stores it for members who are offline, and answers
// with an Ack carrying Ref once it is on disk. Alone deletes everything that was
// stored there before, files too, and is for rooms that a server left.
type Send struct {
	Room  string `json:"room"`
	To    string `json:"to,omitempty"`
	Data  []byte `json:"data"`
	Keep  bool   `json:"keep,omitempty"`
	Alone bool   `json:"alone,omitempty"`
	Ref   int64  `json:"ref,omitempty"`
}

// Box is something sealed that waits on a node for a week, for whoever knows its ID: an invite.
// With Data, an app puts that into a new box, and without, it asks what is in one. The node
// answers both.
type Box struct {
	ID    string `json:"id"`
	Data  []byte `json:"data,omitempty"`
	Alone bool   `json:"alone,omitempty"` // the same login wants nothing else to stay
	// From the node: whether the same login has others there, and why it didn't work.
	Others bool   `json:"others,omitempty"`
	Error  string `json:"error,omitempty"`
}

type Ack struct {
	Room string `json:"room"`
	Ref  int64  `json:"ref"`
	N    int64  `json:"n"`
}

type Message struct {
	Room string `json:"room"`
	From string `json:"from"`
	N    int64  `json:"n,omitempty"`
	Data []byte `json:"data"`
}

const (
	KindMic    = "mic"
	KindScreen = "screen"
	KindCamera = "camera"
	KindSmall  = "small" // the camera once more, for those whose line is too slow for it
)

type Share struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type Participant struct {
	Session  string  `json:"session"`
	Key      string  `json:"key"`
	Muted    bool    `json:"muted"`
	Deafened bool    `json:"deafened"`
	View     string  `json:"view,omitempty"` // see Status
	Most     string  `json:"most,omitempty"`
	Shares   []Share `json:"shares"`
}

type Call struct {
	ID           string        `json:"id"`
	Participants []Participant `json:"participants"`
}

type Calls struct {
	Room  string `json:"room"`
	Calls []Call `json:"calls"`
}

type CallJoin struct {
	Room string `json:"room"`
	Call string `json:"call"`
}

type CallFailed struct {
	Reason string `json:"reason"`
}

// CallSlow names a screen or camera that is too much for the app's line. It gets that
// in pieces until it stops watching.
type CallSlow struct {
	ID string `json:"id"`
	// Turn is false if others have the same trouble, and one of them gives something up
	// first. Smaller cameras are for all of them.
	Turn bool `json:"turn,omitempty"`
}

// RTC targets. Each participant has two peer connections so that neither side
// ever negotiates over the other: the app always offers on "pub", and the node
// always offers on "sub".
const (
	TargetPub = "pub"
	TargetSub = "sub"
)

type RTC struct {
	Target string `json:"target"`
	SDP    string `json:"sdp"`
}

type Unpublish struct {
	ID string `json:"id"`
}

type Watch struct {
	IDs []string `json:"ids"`
}

// Still is a small picture of a screen that someone shares, sealed for the members. With Data, whoever
// shares gives the node a new one. Without, a member of the room asks for it. The node answers with the
// newest that it has, if any, and nobody else hears of that. So asking never makes another one.
type Still struct {
	Room string `json:"room,omitempty"`
	ID   string `json:"id"` // of the share
	Data []byte `json:"data,omitempty"`
}

// MaxStill is how large it can be.
const MaxStill = 16 << 10

type Status struct {
	Muted bool `json:"muted"`
	// Deafened also stops the node from sending them any sound.
	Deafened bool `json:"deafened"`
	// View says which cameras the app shows large, so that the others know how
	// sharp theirs has to be: the id of one, "all" if they have the same size, or
	// "" for none.
	View string `json:"view,omitempty"`
	// Most is the sharpest picture of a camera that the app's line takes: "medium",
	// "small", or "" for any.
	Most string `json:"most,omitempty"`
}
