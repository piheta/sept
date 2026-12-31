package store

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// Size is how large a picture is once it's shown.
type Size struct {
	Width, Height int
	Moving        bool // or it could be, as we don't count the pictures of a GIF
}

// maxSide is the largest one that a format has room for, apart from some that nobody uses.
const maxSide = 1 << 16

var errPicture = errors.New("the picture can't be read")

// Pixels tells how much there is to show. A web view keeps several pictures of a moving one.
func (s Size) Pixels() int {
	if s.Moving {
		return 5 * s.Width * s.Height
	}
	return s.Width * s.Height
}

// SizeOf reads the size from the first bytes of a picture. What its message says about that is only good
// for a place to show it in, and so is the type. The formats are those that the page shows, see files.ts.
func SizeOf(r io.Reader) (Size, error) {
	in := bufio.NewReader(r)
	head, err := in.Peek(30) // no picture is shorter
	if err != nil {
		return Size{}, errPicture
	}
	size, err := Size{}, errPicture
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")):
		size, err = sizeOfPNG(in)
	case bytes.HasPrefix(head, []byte("GIF8")):
		size, err = sizeOfGIF(in)
	case bytes.HasPrefix(head, []byte("\xff\xd8")):
		size, err = sizeOfJPEG(in)
	case bytes.HasPrefix(head, []byte("BM")) && binary.LittleEndian.Uint32(head[14:]) >= 40:
		// Its rows can also go from the top to the bottom, with a height below zero.
		w, h := int(int32(binary.LittleEndian.Uint32(head[18:]))), int(int32(binary.LittleEndian.Uint32(head[22:])))
		size, err = Size{Width: w, Height: max(h, -h)}, nil
	case string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		size, err = sizeOfWebP(head)
	case string(head[4:8]) == "ftyp":
		size, err = sizeOfAVIF(in)
	}
	if err != nil || min(size.Width, size.Height) < 1 || max(size.Width, size.Height) > maxSide {
		return Size{}, errPicture
	}
	return size, nil
}

func sizeOfPNG(in *bufio.Reader) (size Size, err error) {
	in.Discard(8)
	var chunk struct {
		Length uint32
		Type   [4]byte
	}
	for {
		if err := binary.Read(in, binary.BigEndian, &chunk); err != nil {
			return size, err
		}
		switch string(chunk.Type[:]) {
		case "IHDR":
			sides, err := in.Peek(8)
			if err != nil {
				return size, err
			}
			size.Width, size.Height = int(binary.BigEndian.Uint32(sides)), int(binary.BigEndian.Uint32(sides[4:]))
		case "acTL": // comes before the picture, if it moves
			size.Moving = true
			return size, nil
		case "IDAT":
			return size, nil
		}
		if _, err := in.Discard(int(chunk.Length) + 4); err != nil {
			return size, err
		}
	}
}

// sizeOfGIF goes by the first picture as well: Chromium makes all of it as large as that.
func sizeOfGIF(in *bufio.Reader) (Size, error) {
	head := make([]byte, 13)
	if _, err := io.ReadFull(in, head); err != nil {
		return Size{}, err
	}
	size := Size{int(binary.LittleEndian.Uint16(head[6:])), int(binary.LittleEndian.Uint16(head[8:])), true}
	if head[10]&0x80 != 0 { // colours
		in.Discard(3 << (head[10]&7 + 1))
	}
	for {
		switch kind, err := in.ReadByte(); {
		case err != nil:
			return size, err
		case kind == 0x21: // something else about it, in blocks
			in.Discard(1)
			for n, _ := in.ReadByte(); n > 0; n, _ = in.ReadByte() {
				in.Discard(int(n))
			}
		case kind == 0x2c:
			var at struct{ X, Y, Width, Height uint16 }
			err := binary.Read(in, binary.LittleEndian, &at)
			size.Width, size.Height = max(size.Width, int(at.X)+int(at.Width)), max(size.Height, int(at.Y)+int(at.Height))
			return size, err
		default:
			return size, errPicture
		}
	}
}

// sizeOfJPEG refuses one that has two sizes, as not everything goes by the same.
func sizeOfJPEG(in *bufio.Reader) (size Size, err error) {
	in.Discard(2)
	for {
		mark, err := in.ReadByte()
		if err != nil || mark != 0xff {
			return size, errPicture
		}
		for mark == 0xff && err == nil {
			mark, err = in.ReadByte()
		}
		head, err2 := in.Peek(7)
		if err != nil || err2 != nil {
			return size, errPicture
		}
		switch {
		case mark == 0xda: // the picture itself
			return size, nil
		case mark >= 0xc0 && mark <= 0xcf && mark != 0xc4 && mark != 0xc8 && mark != 0xcc:
			if size.Width > 0 {
				return size, errPicture
			}
			size.Height, size.Width = int(binary.BigEndian.Uint16(head[3:])), int(binary.BigEndian.Uint16(head[5:]))
		}
		length := int(binary.BigEndian.Uint16(head))
		if _, err := in.Discard(length); err != nil || length < 2 {
			return size, errPicture
		}
	}
}

func sizeOfWebP(head []byte) (Size, error) {
	le := binary.LittleEndian
	switch string(head[12:16]) {
	case "VP8X":
		return Size{1 + int(le.Uint32(head[23:])>>8), 1 + int(le.Uint32(head[26:])>>8), head[20]&2 != 0}, nil
	case "VP8L":
		bits := le.Uint32(head[21:])
		return Size{Width: 1 + int(bits&0x3fff), Height: 1 + int(bits>>14&0x3fff)}, nil
	case "VP8 ":
		return Size{Width: int(le.Uint16(head[26:]) & 0x3fff), Height: int(le.Uint16(head[28:]) & 0x3fff)}, nil
	}
	return Size{}, errPicture
}

// sizeOfAVIF goes by the largest one in there, as such a file can also have a small picture, and parts. Only
// that box counts, as anything can be in the others. One that moves has its real size in too many places, and
// hardly anyone uses those.
func sizeOfAVIF(in *bufio.Reader) (size Size, err error) {
	var box struct {
		Length uint32
		Type   [4]byte
	}
	for {
		err := binary.Read(in, binary.BigEndian, &box)
		length, name := int(box.Length)-8, string(box.Type[:])
		if err == io.EOF || err == nil && box.Length == 0 && name == "mdat" { // which goes on until the end
			return size, nil
		}
		if err != nil || length < 0 || name == "moov" || name == "meta" && length > 1<<20 {
			return size, errPicture
		}
		if name != "meta" && name != "ftyp" {
			if _, err := in.Discard(length); err != nil {
				return size, err
			}
			continue
		}
		data := make([]byte, min(length, 1<<20))
		if _, err := io.ReadFull(in, data); err != nil {
			return size, err
		}
		if name == "ftyp" && (bytes.Contains(data, []byte("avis")) || !bytes.Contains(data, []byte("avif"))) {
			return size, errPicture
		}
		if name == "ftyp" {
			continue
		}
		for _, part := range bytes.Split(data, []byte("ispe"))[1:] {
			if len(part) >= 12 {
				size.Width = max(size.Width, int(binary.BigEndian.Uint32(part[4:])))
				size.Height = max(size.Height, int(binary.BigEndian.Uint32(part[8:])))
			}
		}
	}
}
