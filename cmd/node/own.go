package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/piheta/sept/internal/invite"
)

// What -own-cert keeps in the data directory. Whoever has the key can pass for this
// node, and whoever has the address can use it.
const (
	keyFile     = "tls-key.pem"
	tokenFile   = "token"
	addressFile = "address"
)

// ownCertificate makes a certificate that nobody vouches for. Apps recognize its key
// by the pin in the node's address, so only the key has to stay the same.
func ownCertificate(dir string) (tls.Certificate, error) {
	text, err := kept(dir, keyFile, func() (string, error) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return "", err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), err
	})
	if err != nil {
		return tls.Certificate{}, err
	}
	broken := fmt.Errorf("%s holds no usable key: put back the right one, or remove it to get a new address",
		filepath.Join(dir, keyFile))
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return tls.Certificate{}, broken
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok {
		return tls.Certificate{}, broken
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Sept node"},
		NotBefore:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2126, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	leaf, err := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, err
}

// ownToken is the access token of a node that wasn't given one.
func ownToken(dir string) (string, error) {
	return kept(dir, tokenFile, func() (string, error) { return rand.Text(), nil })
}

// appAddress is what people enter in the app. Other ports than ours count if host
// names one, for a router that maps them.
func appAddress(host string, port int, token string, cert *x509.Certificate) (string, error) {
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
	}
	return invite.NormalizeNode(token + "~" + invite.Pin(cert) + "@" + host)
}

// kept returns what a file in the data directory holds, and makes it first if there
// is none.
func kept(dir, name string, create func() (string, error)) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	text := strings.TrimSpace(string(data))
	switch {
	case err == nil && text == "":
		return "", fmt.Errorf("%s is empty: put back what was in it, or remove it", filepath.Join(dir, name))
	case err == nil:
		return text, nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	if text, err = create(); err != nil {
		return "", err
	}
	return strings.TrimSpace(text), keep(dir, name, text)
}

// keep writes a file that only we can read. It is complete or not there at all,
// even if the machine fails in between.
func keep(dir, name, text string) error {
	f, err := os.CreateTemp(dir, name+"-*") // always with mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(strings.TrimSpace(text) + "\n")
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
