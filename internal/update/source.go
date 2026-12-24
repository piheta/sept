package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"time"
)

// Only tests change these, with -ldflags.
var (
	home    = "https://github.com/piheta/sept/releases"
	trusted = "GSW43KcXWw7KGnrZwP8D/mGHKX6wxlow+BbvkBJ2PKk="
)

// source finds and downloads releases.
type source struct{ client *http.Client }

func newSource() source {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 20 * time.Second
	return source{&http.Client{Transport: transport}}
}

// latest returns the signed manifest of the newest release, or nothing if there is none.
func (s source) latest(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := s.get(ctx, "/latest/download/"+ManifestName, 0)
	if errors.Is(err, errNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}

// download completes the file at path. It goes on where an earlier attempt was cut off.
func (s source) download(ctx context.Context, version string, f File, path string) error {
	out, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, out)
	if err != nil {
		return err
	}
	if size < f.Size {
		// A connection that died while the computer slept doesn't say so.
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		alive := time.AfterFunc(silence, cancel)
		defer alive.Stop()
		res, err := s.get(ctx, "/download/v"+version+"/"+f.Name, size)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if size > 0 && res.StatusCode != http.StatusPartialContent {
			hash.Reset()
			size = 0
			if _, err := out.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
		in := watched{res.Body, func() { alive.Reset(silence) }}
		n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, f.Size-size))
		size += n
		if err := errors.Join(err, out.Truncate(size), out.Sync()); err != nil {
			return err
		}
	}
	if size < f.Size {
		return errors.New("the download isn't complete")
	}
	if !bytes.Equal(hash.Sum(nil), f.SHA256) {
		return errors.Join(errDamaged, out.Close(), os.Remove(path))
	}
	return nil
}

// silence is how long a download may stand still.
const silence = time.Minute

type watched struct {
	io.Reader
	read func()
}

func (w watched) Read(b []byte) (int, error) {
	n, err := w.Reader.Read(b)
	w.read()
	return n, err
}

var (
	errNotFound = errors.New("the update isn't there")
	errDamaged  = errors.New("the update is damaged. Sept downloads it again")
)

// get requests a file, without its first bytes if we have those.
func (s source) get(ctx context.Context, path string, have int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, home+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Sept")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
		return res, nil
	case http.StatusNotFound:
		err = errNotFound
	default:
		err = fmt.Errorf("the download page answered with an error (HTTP %d)", res.StatusCode)
	}
	res.Body.Close()
	return nil, err
}

// offline tells whether it was the connection that failed.
func offline(err error) bool {
	var failed net.Error
	return errors.As(err, &failed) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, context.Canceled)
}

// inWords keeps addresses, paths and other details out of what people get to see.
func inWords(err error) error {
	for file := (*fs.PathError)(nil); errors.As(err, &file); {
		err = file.Err // such as "no space left on device"
	}
	if offline(err) {
		return errors.New("can't reach GitHub. Check your connection")
	}
	return err
}
