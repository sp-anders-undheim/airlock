// Package muxproto is the small framed protocol spoken between the Core and the airlock-init multiplexer inside a
// session container (through `airlock-init attach`, a Docker exec whose stdin/stdout carry these frames).
//
// Frame: type (1 byte) | payload length (4 bytes, big endian) | payload.
package muxproto

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	Data     byte = 1 // terminal bytes, both directions
	Resize   byte = 2 // client -> init: cols u16, rows u16
	Hello    byte = 3 // client -> init: cols u16, rows u16, then attach id
	Takeover byte = 4 // init -> client: another attachment took over
	Exit     byte = 5 // init -> client: the shell exited (payload: exit code u32)
	Redraw   byte = 6 // client -> init: replay recent output (used after prefix bars)

	MaxPayload = 1 << 20
)

var ErrTooBig = errors.New("muxproto: frame too big")

// Write writes one frame.
func Write(w io.Writer, typ byte, payload []byte) error {
	if len(payload) > MaxPayload {
		return ErrTooBig
	}
	buf := make([]byte, 5+len(payload))
	buf[0] = typ
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(payload)))
	copy(buf[5:], payload)
	_, err := w.Write(buf)
	return err
}

// Read reads one frame.
func Read(r io.Reader) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > MaxPayload {
		return 0, nil, ErrTooBig
	}
	p := make([]byte, n)
	if _, err := io.ReadFull(r, p); err != nil {
		return 0, nil, err
	}
	return h[0], p, nil
}

// Size encodes cols/rows.
func Size(cols, rows int) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint16(b, uint16(clamp(cols)))
	binary.BigEndian.PutUint16(b[2:], uint16(clamp(rows)))
	return b
}

// ParseSize decodes cols/rows (the first 4 bytes of a Resize or Hello payload).
func ParseSize(p []byte) (cols, rows int, ok bool) {
	if len(p) < 4 {
		return 0, 0, false
	}
	return int(binary.BigEndian.Uint16(p)), int(binary.BigEndian.Uint16(p[2:])), true
}

func clamp(v int) int {
	if v < 1 {
		return 1
	}
	if v > 1000 {
		return 1000
	}
	return v
}
