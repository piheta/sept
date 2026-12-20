package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path"

	"golang.org/x/mod/semver"
)

// ManifestName is the file in every release that says what is in it.
const ManifestName = "update.json"

// Signatures of this key are for nothing else, but it costs little to say so.
const purpose = "sept-update-v1\n"

// Manifest describes a release. Its signature covers the version along with the
// files, so an old release can't be passed off as a new one.
type Manifest struct {
	Version string `json:"version"`
	// Files by platform, such as "windows/amd64".
	Files map[string]File `json:"files"`
}

type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 []byte `json:"sha256"`
}

type signed struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
}

// Sign returns the contents of a release's ManifestName.
func Sign(m Manifest, key ed25519.PrivateKey) ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(signed{raw, ed25519.Sign(key, append([]byte(purpose), raw...))})
}

// Open returns the manifest in data, if key signed it.
func Open(data []byte, key ed25519.PublicKey) (m Manifest, err error) {
	var s signed
	if err := json.Unmarshal(data, &s); err != nil {
		return m, errors.New("the update can't be read")
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, append([]byte(purpose), s.Manifest...), s.Signature) {
		return m, errors.New("the update isn't signed by the makers of Sept")
	}
	if err := json.Unmarshal(s.Manifest, &m); err != nil {
		return m, err
	}
	return m, m.validate()
}

func (m Manifest) validate() error {
	if !semver.IsValid("v" + m.Version) {
		return errors.New("the update has no valid version")
	}
	for _, f := range m.Files {
		if f.Name == "" || f.Name != path.Base(f.Name) || f.Size <= 0 || len(f.SHA256) != 32 {
			return errors.New("the update lists a file that can't be right")
		}
	}
	return nil
}

// Trusted is the public key that releases are signed with.
func Trusted() ed25519.PublicKey {
	key, _ := base64.StdEncoding.DecodeString(trusted)
	return key
}
