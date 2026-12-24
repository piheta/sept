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

const (
	prefix     = "sept://join/"
	secretSize = 32
)

var ErrInvalid = errors.New("this invite is not valid")

type Invite struct {
	Name  string `json:"n"`
	Node  string `json:"a"`
	Owner string `json:"o"`
	// Secret is the one the server started with, which its id comes from. Key is there
	// once the owner replaced it.
	Secret []byte `json:"s"`
	Key    *Key   `json:"k,omitempty"`
	// Move is the owner's entry that put the server on Node, if it was on another
	// one before. Members who lost it there find it again with this.
	Move json.RawMessage `json:"m,omitempty"`
}

func NewSecret() []byte {
	secret := make([]byte, secretSize)
	rand.Read(secret) // never fails, see crypto/rand
	return secret
}

func (i Invite) String() string {
	data, err := json.Marshal(i)
	if err != nil {
		panic(err) // strings and bytes always marshal
	}
	return prefix + base64.RawURLEncoding.EncodeToString(data)
}

// Server is the id of the server that a valid invite is for.
func (i Invite) Server() string {
	keys, _ := Derive(i.Secret, i.Owner)
	return keys.Room()
}

func Parse(text string) (Invite, error) {
	encoded, ok := strings.CutPrefix(strings.TrimSpace(text), prefix)
	if !ok {
		return Invite{}, ErrInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Invite{}, ErrInvalid
	}
	var inv Invite
	if err := json.Unmarshal(data, &inv); err != nil {
		return Invite{}, ErrInvalid
	}
	if len(inv.Secret) != secretSize || !identity.ValidKey(inv.Owner) {
		return Invite{}, ErrInvalid
	}
	if inv.Key != nil && !inv.Key.Valid(inv.Server(), inv.Owner) {
		return Invite{}, ErrInvalid
	}
	if inv.Node, err = NormalizeNode(inv.Node); err != nil {
		return Invite{}, ErrInvalid
	}
	return inv, nil
}

// names turns host names outside ASCII into the spelling that DNS uses.
var names = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false))

// NormalizeNode checks a [token][~pin]@host[:port] address and fills in the port.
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
	hostport = net.JoinHostPort(host, port)
	if token != "" {
		return token + "@" + hostport, nil
	}
	return hostport, nil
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

// Pair computes the secret behind the private chat of two people, from what
// identity.Agree gives either of them. Its keys come from Derive with no owner.
func Pair(agreed []byte, a, b string) []byte {
	a, b = min(a, b), max(a, b)
	secret, err := hkdf.Key(sha256.New, agreed, []byte(a+" "+b), "sept-v1 pair", secretSize)
	if err != nil {
		panic(err) // only fails for absurd sizes
	}
	return secret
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

// Knock is what the private chat that these are the keys of is recognised by, in
// the servers that the two have in common. Nobody else can tell whom it is for.
func (k *Keys) Knock() string { return base64.RawURLEncoding.EncodeToString(k.derive("knock", 16)) }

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
