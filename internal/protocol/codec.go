package protocol

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	MaxFrameSize = 16 * 1024 * 1024
)

func ReadFrame(
	r io.Reader,
) (*Frame, error) {

	var size uint32

	if err := binary.Read(
		r,
		binary.BigEndian,
		&size,
	); err != nil {
		return nil, err
	}

	if size == 0 {
		return nil, errors.New("empty frame")
	}

	if size > MaxFrameSize {
		return nil, errors.New("frame too large")
	}

	// Normal 32 KiB transfers need one allocation. Grow larger frames only
	// after receiving data, so a length prefix cannot reserve 16 MiB.
	data := make([]byte, min(int(size), 64<<10))
	for offset := 0; ; {
		if _, err := io.ReadFull(r, data[offset:]); err != nil {
			return nil, err
		}
		if len(data) == int(size) {
			break
		}
		offset = len(data)
		next := make([]byte, min(2*offset, int(size)))
		copy(next, data)
		data = next
	}

	return Decode(data)
}

func WriteFrame(
	w io.Writer,
	f *Frame,
) error {

	data, err := f.Encode()

	if err != nil {
		return err
	}

	size := uint32(len(data))

	if size > MaxFrameSize {
		return errors.New("frame too large")
	}

	packet := make(
		[]byte,
		4+len(data),
	)

	binary.BigEndian.PutUint32(
		packet[:4],
		size,
	)

	copy(
		packet[4:],
		data,
	)

	_, err = w.Write(packet)

	return err
}
