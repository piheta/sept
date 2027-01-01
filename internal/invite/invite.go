// Package invite deals with the shared secret behind every server.
//
// Whoever holds the secret is a member. All other values are derived from it:
// the room id a node uses for routing, and the keys for messages and media.
// Nodes never see the secret, so they can route traffic but not read it.
package invite

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/net/idna"

	"github.com/piheta/sept/internal/identity"
	"github.com/piheta/sept/internal/proto"
)

const secretSize = 32

var (
	ErrInvalid = errors.New("this invite is not valid")
	ErrEnded   = errors.New("this invite doesn't work any more. Ask for a new one")
	ErrNewer   = errors.New("this invite needs a newer version of Sept")
)

type Invite struct {
	Name  string `json:"n"`
	Node  string `json:"a"`
	Owner string `json:"o"`
	// Icon is a small JPEG of the server's picture, if it has one. Only links have it.
	Icon []byte `json:"i,omitempty"`
	// Secret is the one the server started with, which its id comes from. Key is there
	// once the owner replaced it.
	Secret []byte `json:"s"`
	Key    *Key   `json:"k,omitempty"`
	// Move is the owner's entry that put the server on Node, if it was on another
	// one before. Members who lost it there find it again with this.
	Move json.RawMessage `json:"m,omitempty"`
	// List shows that the devices which made these are the owner's.
	List *identity.List `json:"l,omitempty"`
	// Needs is the lowest proto.Version that can use the invite, if not all can.
	Needs int `json:"v,omitempty"`
	// Peer is the other person of a private chat. Such an invite is only ever sealed for a
	// device, and never for a link.
	Peer string `json:"p,omitempty"`
	// Salt makes the code of every link another one.
	Salt []byte `json:"r,omitempty"`
}

func NewSecret() []byte {
	secret := make([]byte, secretSize)
	rand.Read(secret) // never fails, see crypto/rand
	return secret
}

// A link that lets someone in doesn't have the invite, but a code. That leads to a box on a node,
// where the invite waits for a while, see proto.Box. The code is a hash of what is in the box, and
// the box's id and key come from the code. So not even someone with the link can put something else
// behind it.

// Pack seals an invite for a box, and returns the code that leads there.
func (i Invite) Pack() (code string, sealed []byte) {
	i.Salt = NewSecret()
	data, err := json.Marshal(i)
	if err != nil {
		panic(err) // strings and bytes always marshal
	}
	code = codeOf(data)
	return code, Box(code).Seal(data)
}

// Box returns the keys of the box that a code leads to. The node knows it as their Room.
func Box(code string) *Keys {
	secret := sha256.Sum256([]byte("sept-box-v1 " + code))
	keys, err := Derive(secret[:], "")
	if err != nil {
		panic(err) // only fails for secrets of another size
	}
	return keys
}

// codeOf has 26 letters and digits, which no other app takes for formatting.
func codeOf(data []byte) string {
	sum := sha256.Sum256(append([]byte("sept-invite-v1 "), data...))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:16])
}

// Server is the id of the server that a valid invite is for, if we are me.
func (i Invite) Server(me string) string {
	if i.Peer != "" && len(i.Secret) == 0 {
		return Chat(me, i.Peer)
	}
	keys, err := Derive(i.Secret, i.Owner)
	if err != nil {
		return ""
	}
	return keys.Room()
}

// Chat is the id of the private chat of two people. Both know it without asking the other,
// and it says nothing about the chat's keys.
func Chat(a, b string) string {
	sum := sha256.Sum256([]byte("sept-chat-v1 " + min(a, b) + " " + max(a, b)))
	return base64.RawURLEncoding.EncodeToString(sum[:24])
}

// Unpack opens what was in the box of a code.
func Unpack(code string, sealed []byte) (Invite, error) {
	data, err := Box(code).Open(sealed)
	if err != nil || codeOf(data) != code {
		return Invite{}, ErrEnded
	}
	var inv Invite
	err = json.Unmarshal(data, &inv)
	if inv.Needs > proto.Version {
		return Invite{}, ErrNewer // whatever else is wrong with it
	}
	if err != nil || len(inv.Secret) != secretSize || !identity.ValidKey(inv.Owner) || inv.Peer != "" {
		return Invite{}, ErrInvalid
	}
	if inv.Key != nil && !inv.Key.Valid(inv.Server(""), inv.Owner) {
		return Invite{}, ErrInvalid
	}
	if inv.Node, err = NormalizeNode(inv.Node); err != nil {
		return Invite{}, ErrInvalid
	}
	return inv, nil
}

// names turns host names outside ASCII into the spelling that DNS uses.
var names = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false))

// maxHost is how long a host name can be.
const maxHost = 253

// NormalizeNode checks a [token][~pin]@host[:port] address and fills in the port. People see the host
// of what others sent them, so nothing else can be in there.
func NormalizeNode(address string) (string, error) {
	address = strings.TrimSpace(address)
	token, hostport := SplitToken(address)
	if hostport == "" || strings.ContainsAny(hostport, "/?#@ ") {
		return "", errors.New("enter a node address like node.example.com or localhost:7378")
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host, port = strings.Trim(hostport, "[]"), strconv.Itoa(proto.DefaultPort)
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || host == "" {
		return "", errors.New("the node's port must be a number from 1 to 65535")
	}
	if _, err := netip.ParseAddr(host); err != nil {
		if host, err = names.ToASCII(host); err != nil {
			return "", errors.New("that isn't a valid host name")
		}
	}
	if len(host) > maxHost || strings.ContainsFunc(host, odd) {
		return "", errors.New("that isn't a valid host name")
	}
	hostport = net.JoinHostPort(host, port)
	if token != "" {
		return token + "@" + hostport, nil
	}
	return hostport, nil
}

// odd tells whether a character is in no host name and in no IP address.
func odd(r rune) bool {
	return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-_.:%", r)
}

// SplitToken separates what comes before the @ of a node address, if anything: the
// access token and the pin, see SplitPin.
func SplitToken(address string) (token, hostport string) {
	if at := strings.LastIndexByte(address, '@'); at >= 0 {
		return address[:at], address[at+1:]
	}
	return "", address
}

// SplitPin separates the access token from the pin. A pin stands for the key of a
// node that made its own certificate, which nobody else vouches for, see Pin.
func SplitPin(token string) (access, pin string) {
	at := strings.LastIndexByte(token, '~')
	if at < 0 {
		return token, ""
	}
	pin = token[at+1:]
	_, err := base64.RawURLEncoding.Strict().DecodeString(pin)
	// The length of the text, since decoding skips line breaks.
	if err != nil || len(pin) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return token, "" // just a token with a ~ in it
	}
	return token[:at], pin
}

// Pin returns what identifies the key of a certificate in a node address.
func Pin(cert *x509.Certificate) string {
	hash := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

type Keys struct {
	secret []byte
	owner  string
	room   string
	aead   cipher.AEAD
}

// Derive computes a server's keys. They depend on the owner too, so an invite
// that names someone else as the owner leads to a different, empty server.
func Derive(secret []byte, owner string) (*Keys, error) {
	if len(secret) != secretSize {
		return nil, ErrInvalid
	}
	k := &Keys{secret: secret, owner: owner}
	aead, err := chacha20poly1305.NewX(k.derive("messages", chacha20poly1305.KeySize))
	if err != nil {
		return nil, err
	}
	k.aead = aead
	k.room = base64.RawURLEncoding.EncodeToString(k.derive("room", 24))
	return k, nil
}

func (k *Keys) derive(purpose string, size int) []byte {
	out, err := hkdf.Key(sha256.New, k.secret, []byte(k.owner), "sept-v1 "+purpose, size)
	if err != nil {
		panic(err) // only fails for absurd sizes
	}
	return out
}

// Room is the id a node knows this server by.
func (k *Keys) Room() string { return k.room }

// Call is the id a node knows a voice channel by.
func (k *Keys) Call(channel string) string {
	return base64.RawURLEncoding.EncodeToString(k.derive("call "+channel, 18))
}

// Media is the key all audio and video in a voice channel is encrypted with,
// after another round of derivation per stream.
func (k *Keys) Media(channel string) []byte { return k.derive("media "+channel, 32) }

func (k *Keys) Seal(plain []byte) []byte {
	nonce := make([]byte, chacha20poly1305.NonceSizeX, chacha20poly1305.NonceSizeX+len(plain)+chacha20poly1305.Overhead)
	rand.Read(nonce)
	return k.aead.Seal(nonce, nonce, plain, nil)
}

func (k *Keys) Open(sealed []byte) ([]byte, error) {
	if len(sealed) < chacha20poly1305.NonceSizeX {
		return nil, fmt.Errorf("sealed payload too short")
	}
	return k.aead.Open(nil, sealed[:chacha20poly1305.NonceSizeX], sealed[chacha20poly1305.NonceSizeX:], nil)
}
