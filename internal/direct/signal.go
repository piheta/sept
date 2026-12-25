package direct

import (
	"strconv"
	"strings"

	"github.com/piheta/sept/internal/identity"
)

// Kinds of signals. Only someone who wants to be connected directly sends any,
// and addresses are only in an offer and its answer.
const (
	Ready  = "ready"  // I would like to be connected to you
	Offer  = "offer"  // here I am
	Answer = "answer" // and here I am
)

// Apps up to 0.7 use v1. They don't know about new keys, see proto.Version.
const signalContext = "sept-direct-v2"

// Signal is what two people tell each other to get connected. It can take any
// way there is, through a node or someone else, because it is signed. Nobody on
// the way can put themselves in the middle: Print is what the connection's own
// encryption is checked against.
//
// The names are short because a signal has to fit in a single datagram.
type Signal struct {
	Kind string `json:"k"`
	// ID is chosen by whoever offers, and names the connection that comes of it.
	ID   string `json:"i,omitempty"`
	From string `json:"f"`
	To   string `json:"t"`
	// At increases with every signal from someone, in milliseconds. Older ones are
	// repeated by someone else.
	At int64 `json:"a"`
	Params
	Sig []byte `json:"s"`
}

// Params are what one side needs to know to reach the other.
type Params struct {
	User  string   `json:"u,omitempty"`
	Pass  string   `json:"p,omitempty"`
	Print []byte   `json:"c,omitempty"` // SHA-256 of the certificate
	Addrs []string `json:"w,omitempty"`
}

const (
	maxAddrs = 8
	maxField = 64
)

func (s Signal) parts(server string) [][]byte {
	return [][]byte{
		[]byte(server), []byte(s.Kind), []byte(s.ID), []byte(s.From), []byte(s.To), []byte(strconv.FormatInt(s.At, 10)),
		[]byte(s.User), []byte(s.Pass), s.Print, []byte(strings.Join(s.Addrs, " ")),
	}
}

// Sign completes a signal from us.
func (s Signal) Sign(id *identity.Identity, server string) Signal {
	s.From = id.Key()
	s.Sig = id.Sign(signalContext, s.parts(server)...)
	return s
}

// Valid tells whether From really sent this signal, in this server.
func (s Signal) Valid(server string) bool {
	if len(s.ID) > maxField || len(s.User) > maxField || len(s.Pass) > maxField || len(s.Addrs) > maxAddrs {
		return false
	}
	if s.Kind != Ready && (s.ID == "" || s.User == "" || s.Pass == "" || len(s.Print) != 32) {
		return false
	}
	return identity.Verify(s.From, signalContext, s.Sig, s.parts(server)...)
}
