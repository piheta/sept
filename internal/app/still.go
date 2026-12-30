package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"log/slog"

	"github.com/piheta/sept/internal/proto"
)

// People outside a call can look at a small still picture of each screen in it, which isn't new: whoever
// shares makes one when the screen begins, and another every few minutes, see STILL in the page. The
// node has the newest, which it can't open, and gives it to members who ask. Nothing that they do makes
// one come sooner. Otherwise someone could follow a screen without being in the call.

const (
	// stillSize is what every picture is filled up to, or its size would tell the node how much is on
	// the screen.
	stillSize = 10 << 10
	// maxStillSide is far more than there is, for pictures that take up gigabytes once they are shown.
	maxStillSide = 1024
)

// CallStill gives the node a picture of a screen that we share: a JPEG in base64, and when it was made.
func (a *App) CallStill(id, picture string, at int64) error {
	data, err := base64.StdEncoding.DecodeString(picture)
	if err != nil {
		return err
	}
	if len(data) > stillSize {
		return errors.New("the picture is too large")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.servers[a.call]
	if s == nil {
		return errors.New("not in a call")
	}
	return a.sendInCall(proto.TStill, proto.Still{ID: id, Data: sealStill(s, id, data, at)})
}

// LookAt asks the node for the picture of a screen in a call that we aren't in. If there is one, it comes
// as an event.
func (a *App) LookAt(server, screen string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := a.server(server)
	if err != nil {
		return err
	}
	return s.link.conn.Send(proto.TStill, proto.Still{Room: s.keys.Room(), ID: screen})
}

func (a *App) still(s *server, d proto.Still) {
	picture, at, err := openStill(s, d)
	if err != nil {
		slog.Warn("bad picture of a screen", "error", err)
		return
	}
	a.emit(EventStill, StillEvent{Server: s.ID, Screen: d.ID, Picture: picture, At: at})
}

// sealStill puts the screen's id in there as well, or the node could pass the picture off as another's.
func sealStill(s *server, id string, picture []byte, at int64) []byte {
	plain := make([]byte, 8+stillSize, 8+stillSize+len(id))
	binary.BigEndian.PutUint64(plain, uint64(at))
	copy(plain[8:], picture)
	return s.keys.Seal(append(plain, id...))
}

func openStill(s *server, d proto.Still) (picture []byte, at int64, err error) {
	plain, err := s.keys.Open(d.Data)
	if err != nil {
		return nil, 0, err
	}
	if len(plain) < 8+stillSize || string(plain[8+stillSize:]) != d.ID {
		return nil, 0, errors.New("not a picture of this screen")
	}
	picture, at = plain[8:8+stillSize], int64(binary.BigEndian.Uint64(plain))
	size, err := jpeg.DecodeConfig(bytes.NewReader(picture))
	if err == nil && max(size.Width, size.Height) > maxStillSide {
		err = errors.New("the picture is too large")
	}
	return picture, at, err
}
