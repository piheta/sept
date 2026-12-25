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

// Version goes up when older apps can't keep up with newer ones any more. A node
// turns away apps that are older than itself, and tells the others how new it is.
//
//	1: servers can get a new key. Apps up to 0.7 would stay behind and not notice.
const Version = 1

// TooOld is the code that a node closes the connection to an older app with.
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
	TForget    = "forget"
)

// TRTC carries SDP in both directions.
const TRTC = "rtc"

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
	// Addrs are the node's addresses for calls. They also tell apps their own
	// address on the internet, see direct.Reflect.
	Addrs []string `json:"addrs,omitempty"`
	// Cameras means the node takes shares of KindCamera. Nodes up to 0.3 refuse
	// them, and say nothing here.
	Cameras bool `json:"cameras,omitempty"`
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
	// Done means the app has caught up with everything stored.
	Done bool `json:"done,omitempty"`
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
// with an Ack carrying Ref once it is on disk. Once lets someone else in the room
// delete it after they have it, see Forget. Alone deletes everything that was stored
// there before, files too, and is for rooms that a server left.
type Send struct {
	Room  string `json:"room"`
	To    string `json:"to,omitempty"`
	Data  []byte `json:"data"`
	Keep  bool   `json:"keep,omitempty"`
	Once  bool   `json:"once,omitempty"`
	Alone bool   `json:"alone,omitempty"`
	Ref   int64  `json:"ref,omitempty"`
}

// Forget tells the node that we have what it stored in a room up to Upto. It
// deletes what others sent there with Once. Nodes from before 0.2 ignore it, and
// keep such payloads as long as any other.
type Forget struct {
	Room string `json:"room"`
	Upto int64  `json:"upto"`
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

type Status struct {
	Muted    bool `json:"muted"`
	Deafened bool `json:"deafened"`
	// View says which cameras the app shows large, so that the others know how
	// sharp theirs has to be: the id of one, "all" if they have the same size, or
	// "" for none.
	View string `json:"view,omitempty"`
}
