package store

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"strings"
	"unicode/utf8"
)

// What a person shows of themselves besides their name. Each part is an entry of
// its own in every server they are in, so changing one doesn't repeat the others.
const (
	PartPicture    = "picture"
	PartBackground = "background"
	PartAbout      = "about"
)

const (
	MaxAbout = 300
	// MaxPicture keeps an entry small enough for versions of the app that only
	// pass it on, and the history small when someone changes theirs often.
	MaxPicture     = 45 << 10
	maxPictureSide = 2048
	// MaxMoving is the size of a GIF. Those travel like files, and an entry only
	// has a still picture to show until the GIF is there, or instead of it.
	MaxMoving = 10 << 20
)

// Profile has the ids of pictures, and is empty where a person set nothing. The
// id of a picture that moves is "still.moving".
type Profile struct{ Picture, Background, About string }

const idSize = 43 // of either part

// pictureID names a picture by its contents.
func pictureID(data []byte, moving *File) string {
	if len(data) == 0 {
		return ""
	}
	sum := sha256.Sum256(data)
	id := base64.RawURLEncoding.EncodeToString(sum[:])
	if moving != nil {
		id += "." + moving.ID()
	}
	return id
}

// picture returns what the tables keep of an entry with one, besides the picture itself: its id,
// and the File of its moving version in JSON.
func (e Entry) picture() (id string, file []byte) {
	if len(e.Files) == 0 {
		return pictureID(e.Data, nil), nil
	}
	return pictureID(e.Data, &e.Files[0]), []byte(asJSON(e.Files[0]))
}

func validShown(e Entry) error {
	return cmp.Or(validPicture(e.Data), validMoving(e.Data, e.Files))
}

func validMoving(still []byte, files []File) error {
	if len(files) == 0 {
		return nil
	}
	f := files[0]
	if len(files) > 1 || len(still) == 0 || f.Type != "image/gif" || f.Size > MaxMoving {
		return errors.New("bad moving picture")
	}
	return f.Check()
}

// CheckGIF tells whether a GIF has a size worth showing.
func CheckGIF(r io.Reader) error {
	in := bufio.NewReader(r)
	kind, _ := in.Peek(4)
	size, err := SizeOf(in)
	if err != nil || string(kind) != "GIF8" { // it has to be one, whatever someone's app says
		return errors.New("the GIF can't be read")
	}
	return validSides(image.Config{Width: size.Width, Height: size.Height})
}

func validSides(size image.Config) error {
	if size.Width < 1 || size.Height < 1 || size.Width > maxPictureSide || size.Height > maxPictureSide {
		return fmt.Errorf("pictures can be at most %d pixels wide and high", maxPictureSide)
	}
	return nil
}

// validPicture accepts small JPEGs, or nothing to remove a picture. Others could
// be tiny files that take up gigabytes once they are shown.
func validPicture(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if len(data) > MaxPicture {
		return errors.New("the picture is too large")
	}
	size, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return errors.New("the picture can't be read")
	}
	return validSides(size)
}

func validAbout(text string) error {
	if utf8.RuneCountInString(text) > MaxAbout {
		return fmt.Errorf("this can be at most %d characters", MaxAbout)
	}
	return nil
}

// Profile is our own.
func (s *Store) Profile() (p Profile, err error) {
	err = s.db.QueryRow(`SELECT
		coalesce((SELECT value FROM own_profile WHERE part = 'picture'), ''),
		coalesce((SELECT value FROM own_profile WHERE part = 'background'), ''),
		coalesce((SELECT value FROM own_profile WHERE part = 'about'), '')`).Scan(&p.Picture, &p.Background, &p.About)
	return p, err
}

// SetAbout changes our own description.
func (s *Store) SetAbout(text string) error {
	text = strings.TrimSpace(text)
	if err := validAbout(text); err != nil {
		return err
	}
	return s.setPart(PartAbout, text, nil, nil)
}

// SetPicture changes our own picture or background to that of an entry, or removes it if that
// has none.
func (s *Store) SetPicture(part string, e Entry) error {
	if part != PartPicture && part != PartBackground {
		return errors.New("no such picture")
	}
	if err := validShown(e); err != nil {
		return err
	}
	id, file := e.picture()
	return s.setPart(part, id, e.Data, file)
}

func (s *Store) setPart(part, value string, data, file []byte) error {
	_, err := s.db.Exec(`INSERT INTO own_profile (part, value, data, file) VALUES (?1, ?2, ?3, ?4)
		ON CONFLICT DO UPDATE SET value = ?2, data = ?3, file = ?4`, part, value, data, file)
	return err
}

// Moving is a GIF in a profile. Server is where it was shown, or empty for our
// own.
type Moving struct {
	Server, ID string
	File       File
	Owned      bool // by the server, rather than by a person in it
}

// pictures are the icons and backgrounds that servers have now, and their entries, in SQL.
const pictures = `servers v JOIN now p ON p.server = v.id AND p.part IN ('icon', 'background')
	JOIN entries e ON e.server = p.server AND e.id = p.id WHERE p.value <> ''`

// Moving lists the GIFs in all profiles, and in the icons and backgrounds of servers.
func (s *Store) Moving() ([]Moving, error) {
	rows, err := s.db.Query(`SELECT '', substr(value, ?1), file, false FROM own_profile WHERE length(value) >= ?1 AND part IN ('picture', 'background')
		UNION ALL SELECT server, substr(value, ?1), file, false FROM profiles WHERE length(value) >= ?1 AND part IN ('picture', 'background')
		UNION ALL SELECT p.server, substr(p.value, ?1), `+said+`, true FROM `+pictures+` AND length(p.value) >= ?1`, idSize+2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Moving
	for rows.Next() {
		var m Moving
		var file []byte
		if err := rows.Scan(&m.Server, &m.ID, &file, &m.Owned); err != nil {
			return nil, err
		}
		if !m.Owned {
			err = json.Unmarshal(file, &m.File)
		} else if files := filesOf(file); len(files) > 0 {
			m.File = files[0]
		}
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ShowProfile writes the parts of our profile to a server's history that it
// doesn't have yet.
func (s *Store) ShowProfile(server string) error {
	name, err := s.Name()
	if err != nil {
		return err
	}
	rows, err := s.db.Query(`SELECT o.part, o.value, o.data, o.file FROM own_profile o
		LEFT JOIN profiles p ON p.server = ? AND p.key = ? AND p.part = o.part
		WHERE o.value <> coalesce(p.value, '')`, server, s.Me())
	if err != nil {
		return err
	}
	defer rows.Close()
	var changes []Entry
	for rows.Next() {
		e := Entry{Kind: KindProfile, Name: name}
		var value string
		var file []byte
		if err := rows.Scan(&e.Type, &value, &e.Data, &file); err != nil {
			return err
		}
		if len(file) > 0 {
			var moving *File
			if err := json.Unmarshal(file, &moving); err != nil {
				return err
			}
			if moving != nil {
				e.Files = []File{*moving}
			}
		}
		if e.Type == PartAbout {
			e.Text = value
		}
		changes = append(changes, e)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, e := range changes {
		if _, err := s.Append(server, e); err != nil {
			return err
		}
	}
	return nil
}

// Picture returns the JPEG with the given id, without a part for a moving one, or
// nil if nobody shows it (any more). It may be a profile's or a server's.
func (s *Store) Picture(id string) ([]byte, error) {
	rows, err := s.db.Query(`SELECT data, NULL FROM own_profile WHERE part IN ('picture', 'background') AND substr(value, 1, ?2) = ?1
		UNION ALL SELECT data, NULL FROM profiles WHERE part IN ('picture', 'background') AND substr(value, 1, ?2) = ?1
		UNION ALL SELECT NULL, `+said+` FROM `+pictures+` AND substr(p.value, 1, ?2) = ?1`, id, idSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var data, entry []byte
		if err := rows.Scan(&data, &entry); err != nil {
			return nil, err
		}
		if c := (content{}); len(entry) > 0 && json.Unmarshal(entry, &c) == nil {
			data = c.Data
		}
		// The id is made from the picture, so nobody can show theirs under another's.
		if len(data) > 0 && pictureID(data, nil) == id {
			return data, nil
		}
	}
	return nil, rows.Err()
}
