package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"golang.org/x/mod/semver"
)

// Only tests change these, with -ldflags.
var (
	home    = "https://github.com/piheta/sept/releases"
	trusted = "GSW43KcXWw7KGnrZwP8D/mGHKX6wxlow+BbvkBJ2PKk="
)

// source finds and downloads releases.
type source struct {
	progress func(percent int)
	client   *http.Client
}

func newSource(progress func(percent int)) *source {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 20 * time.Second
	return &source{progress, &http.Client{Transport: transport, Timeout: time.Hour}}
}

func (s *source) Name() string { return "Sept" }

// Check returns nil if there is nothing newer.
func (s *source) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := s.get(ctx, home+"/latest/download/"+ManifestName)
	if errors.Is(err, errNotFound) {
		return nil, nil // no release yet
	}
	if err != nil {
		return nil, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, 1<<20))
	if err != nil {
		return nil, inWords(err)
	}
	m, err := Open(data, Trusted())
	if err != nil || semver.Compare("v"+m.Version, "v"+req.CurrentVersion) <= 0 {
		return nil, err
	}
	// GitHub never lists a prerelease as the latest, but whoever can change
	// releases could put one there. A stable version only updates to another.
	if semver.Prerelease("v"+m.Version) != "" && semver.Prerelease("v"+req.CurrentVersion) == "" {
		return nil, nil
	}
	f, ok := m.Files[req.Platform+"/"+req.Arch]
	if !ok {
		return nil, nil // not for this kind of computer
	}
	return &updater.Release{
		Version:      m.Version,
		Artifact:     updater.Artifact{Filename: f.Name, Size: f.Size, Platform: req.Platform, Arch: req.Arch},
		Verification: &updater.Verification{DigestAlgo: "sha256", Digest: f.SHA256},
	}, nil
}

func (s *source) Download(ctx context.Context, r *updater.Release, dst io.Writer, onProgress func(written, total int64)) error {
	body, err := s.get(ctx, home+"/download/v"+r.Version+"/"+r.Artifact.Filename)
	if err != nil {
		return err
	}
	defer body.Close()
	size, done, shown := r.Artifact.Size, int64(0), -1
	in := io.LimitReader(body, size+1)
	buf := make([]byte, 64<<10)
	for {
		n, err := in.Read(buf)
		if _, err := dst.Write(buf[:n]); err != nil {
			return err
		}
		done += int64(n)
		onProgress(done, size)
		if percent := int(min(done*100/size, 100)); percent != shown {
			shown = percent
			s.progress(percent)
		}
		switch {
		case err == io.EOF && done == size:
			return nil
		case err == io.EOF || done > size:
			return errors.New("the download isn't complete")
		case err != nil:
			return inWords(err)
		}
	}
}

var errNotFound = errors.New("the update isn't there")

func (s *source) get(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Sept")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, inWords(err)
	}
	if res.StatusCode == http.StatusOK {
		return res.Body, nil
	}
	res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	return nil, fmt.Errorf("the download page answered with an error (HTTP %d)", res.StatusCode)
}

// inWords keeps addresses and other details out of what people get to see.
func inWords(err error) error {
	var failed net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case errors.As(err, &failed) && failed.Timeout():
		return errors.New("GitHub didn't answer in time")
	case errors.As(err, &failed), errors.Is(err, io.ErrUnexpectedEOF), strings.Contains(err.Error(), "connection reset"):
		return errors.New("can't reach GitHub. Check your connection")
	}
	return err
}
