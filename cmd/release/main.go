// Command release signs the files of a release, so that apps accept them as an
// update. With -new-key it makes the key for that.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/piheta/sept/internal/update"
)

// names of the files that apps replace themselves with, by platform. Apps that are
// already out there look for these.
var names = map[string]string{
	"darwin/arm64":  "sept-macos.zip",
	"darwin/amd64":  "sept-macos.zip",
	"windows/amd64": "sept-windows-amd64.exe",
	"windows/arm64": "sept-windows-arm64.exe",
	"linux/amd64":   "sept-linux-amd64.tar.gz",
	"linux/arm64":   "sept-linux-arm64.tar.gz",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run() error {
	newKey := flag.String("new-key", "", "make a key, write it to this file and print its public half")
	dir := flag.String("dir", "", "directory with the files of the release")
	version := flag.String("version", "", "version of the release, such as 1.2.3")
	flag.Parse()
	if *newKey != "" {
		return makeKey(*newKey)
	}

	seed, err := base64.StdEncoding.DecodeString(os.Getenv("SEPT_UPDATE_KEY"))
	if err != nil || len(seed) != ed25519.SeedSize {
		return fmt.Errorf("SEPT_UPDATE_KEY has to hold the key that -new-key wrote")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !update.Trusted().Equal(key.Public()) {
		return fmt.Errorf("apps don't trust this key, see internal/update/source.go")
	}
	m := update.Manifest{Version: *version, Files: map[string]update.File{}}
	for platform, name := range names {
		if m.Files[platform], err = describe(*dir, name); err != nil {
			return err
		}
	}
	data, err := update.Sign(m, key)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(*dir, update.ManifestName), data, 0o644)
}

func describe(dir, name string) (update.File, error) {
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return update.File{}, err
	}
	defer f.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, f)
	return update.File{Name: name, Size: size, SHA256: hash.Sum(nil)}, err
}

func makeKey(path string) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, base64.StdEncoding.EncodeToString(private.Seed())); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(public))
	return f.Close()
}
