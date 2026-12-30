package sfu

import "github.com/pion/webrtc/v4"

// colourSpace is how browsers tell each other what the numbers in a picture mean. It travels beside
// the picture, and Chromium says it nowhere else. Whoever doesn't hear of it has to guess, and shows
// wrong colours.
const colourSpace = "http://www.webrtc.org/experiments/rtp-hdrext/color-space"

// colours are the primaries, the curve and the matrix, as numbers from ITU-T H.273, and then the
// range and where the colour samples are.
type colours [4]byte

// coloursFrom makes what viewers hear of what the publisher said, if anything. The matrix and the
// range are as it said. The primaries and the curve are always those of sRGB, which screens have.
// Chromium names those of television for them, and shows both the same. A Mac doesn't, and dark
// greys come out too dark or too bright.
func coloursFrom(said []byte) colours {
	c := colours{1, 13, 1, 1 << 4} // BT.709, sRGB, BT.709, and limited range
	if len(said) == len(c) && said[2] != 2 {
		c[2], c[3] = said[2], said[3] // 2 means that they don't know
	}
	return c
}

// colourNumber is the number under which a connection tells the colours, or 0.
func colourNumber(agreed []webrtc.RTPHeaderExtensionParameter) uint8 {
	for _, e := range agreed {
		if e.URI == colourSpace {
			return uint8(e.ID)
		}
	}
	return 0
}
