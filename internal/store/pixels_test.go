package store

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"testing"
)

func TestSizeOfPictures(t *testing.T) {
	picture := image.NewPaletted(image.Rect(0, 0, 6, 4), color.Palette{color.Black, color.White})
	made := func(encode func(io.Writer) error) []byte {
		var out bytes.Buffer
		if err := encode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}
	kept := func(text string) []byte { return must(base64.StdEncoding.DecodeString(text))(t) }
	aPNG := made(func(w io.Writer) error { return png.Encode(w, picture) })
	aJPEG := made(func(w io.Writer) error { return jpeg.Encode(w, picture, nil) })
	aGIF := made(func(w io.Writer) error { return gif.Encode(w, picture, nil) })
	aBMP := append([]byte("BM"), make([]byte, 60)...)
	aBMP[14], aBMP[18], aBMP[22] = 40, 6, 4
	upsideDown := bytes.Clone(aBMP)
	binary.LittleEndian.PutUint32(upsideDown[22:], ^uint32(3)) // -4
	aWebP := kept("UklGRjwAAABXRUJQVlA4IDAAAADQAQCdASoGAAQAAgA0JaACdLoB+AADsAD+8MQL/yC5YXXI1/8gP+QH/ID/+PIAAAA=")
	anAVIF := kept("AAAAHGZ0eXBhdmlmAAAAAG1pZjFhdmlmbWlhZgAAANZtZXRhAAAAAAAAACFoZGxyAAAAAAAAAABwaWN0AAAAAAAAAAAAAAAAAAAAACJpbG9jAAAAAERAAAEAAQAAAAAA+gABAAAAAAAAACgAAAAjaWluZgAAAAAAAQAAABVpbmZlAgAAAAABAABhdjAxAAAAAA5waXRtAAAAAAABAAAAVmlwcnAAAAA4aXBjbwAAAAxhdjFDgQAMAAAAABRpc3BlAAAAAAAAAAYAAAAEAAAAEHBpeGkAAAAAAwgICAAAABZpcG1hAAAAAAAAAAEAAQOBAgMAAAAwbWRhdBIACggYCG7RAQ0GhDIaGUeHhiGHnnnmgAAAkEDJHGFLi9GPUUVOpKA=")

	// What the first picture of a GIF says about itself comes after its colours and settings.
	at := bytes.LastIndexByte(aGIF[:len(aGIF)-10], 0x2c)
	larger := bytes.Clone(aGIF)
	binary.LittleEndian.PutUint16(larger[at+5:], 3000)
	twoSizes := bytes.Clone(aJPEG)
	size := bytes.Index(twoSizes, []byte{0xff, 0xc0})
	length := 2 + int(binary.BigEndian.Uint16(twoSizes[size+2:]))
	twoSizes = append(append(bytes.Clone(twoSizes[:size+length]), twoSizes[size:size+length]...), twoSizes[size+length:]...)
	moves := append(append(bytes.Clone(aPNG[:33]), "\x00\x00\x00\x08acTL\x00\x00\x00\x02\x00\x00\x00\x00crc!"...), aPNG[33:]...)
	// Other boxes of an AVIF can have anything in them. One that moves isn't shown.
	box := func(name, data string) string {
		return string(binary.BigEndian.AppendUint32(nil, uint32(8+len(data)))) + name + data
	}
	decoy := []byte(string(anAVIF[:28]) + box("free", "ispe\x00\x00\x00\x00\x00\x00\x0b\xb8\x00\x00\x0b\xb8") + string(anAVIF[28:]))
	movesToo := []byte(string(anAVIF[:28]) + box("moov", "tracks") + string(anAVIF[28:]))
	saysSo := bytes.Replace(anAVIF, []byte("miaf"), []byte("avis"), 1)
	huge := bytes.Clone(aPNG)
	binary.BigEndian.PutUint32(huge[16:], 1<<31)

	for name, v := range map[string]struct {
		data []byte
		want Size
	}{
		"PNG":            {aPNG, Size{6, 4, false}},
		"moving PNG":     {moves, Size{6, 4, true}},
		"huge PNG":       {huge, Size{}},
		"JPEG":           {aJPEG, Size{6, 4, false}},
		"two sizes":      {twoSizes, Size{}},
		"GIF":            {aGIF, Size{6, 4, true}},
		"larger picture": {larger, Size{3000, 4, true}},
		"BMP":            {aBMP, Size{6, 4, false}},
		"BMP from above": {upsideDown, Size{6, 4, false}},
		"WebP":           {aWebP, Size{6, 4, false}},
		"lossless WebP":  {kept("UklGRhwAAABXRUJQVlA4TA8AAAAvBcAAAAcQ/Y/+ByKi/wEA"), Size{6, 4, false}},
		"clear WebP":     {kept("UklGRmAAAABXRUJQVlA4WAoAAAAQAAAABQAAAwAAQUxQSAoAAAABB1DAiAhERP8DVlA4IDAAAADQAQCdASoGAAQAAgA0JaACdLoB+AADsAD+8MQL/yC5YXXI1/8gP+QH/ID/+PIAAAA="), Size{6, 4, false}},
		"moving WebP":    {kept("UklGRsQAAABXRUJQVlA4WAoAAAACAAAABQAAAwAA"), Size{6, 4, true}},
		"AVIF":           {anAVIF, Size{6, 4, false}},
		"AVIF and more":  {decoy, Size{6, 4, false}},
		"moving AVIF":    {movesToo, Size{}},
		"AVIF sequence":  {saysSo, Size{}},
		"text":           {[]byte("GIF, PNG and JPEG are formats of pictures."), Size{}},
		"nothing":        {nil, Size{}},
	} {
		if got, err := SizeOf(bytes.NewReader(v.data)); got != v.want || (err == nil) != (v.want.Width > 0) {
			t.Errorf("%s: %+v and %v, want %+v", name, got, err, v.want)
		}
		for n := range v.data { // cut off anywhere, it's the same or an error
			if got, err := SizeOf(bytes.NewReader(v.data[:n])); err == nil && got != v.want {
				t.Errorf("%s: %+v after %d bytes", name, got, n)
			}
		}
	}
	if a, b := (Size{6, 4, false}).Pixels(), (Size{6, 4, true}).Pixels(); a != 24 || b != 120 {
		t.Errorf("%d and %d pixels", a, b)
	}
	if err := CheckGIF(bytes.NewReader(aGIF)); err != nil {
		t.Error(err)
	}
	for _, data := range [][]byte{larger, aPNG, anAVIF, nil} {
		if CheckGIF(bytes.NewReader(data)) == nil {
			t.Errorf("%.8q passes for a small GIF", data)
		}
	}
}
