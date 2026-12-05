package coreclient

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const remoteFrameMax = 64 << 20

var errRemoteFrameTooLarge = errors.New("coreclient: frame exceeds 64 MiB limit")

func readRemoteFrame(reader io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(header[:])
	if size > remoteFrameMax {
		return nil, fmt.Errorf("%w: %d bytes", errRemoteFrameTooLarge, size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(reader, payload); err != nil {
		return nil, fmt.Errorf("coreclient: read frame: %w", err)
	}
	return payload, nil
}

func writeRemoteFrame(writer io.Writer, payload []byte) error {
	if len(payload) > remoteFrameMax {
		return fmt.Errorf("%w: %d bytes", errRemoteFrameTooLarge, len(payload))
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(payload)))
	if err := writeRemoteAll(writer, header[:]); err != nil {
		return err
	}
	return writeRemoteAll(writer, payload)
}

func writeRemoteAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := writer.Write(data)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}
