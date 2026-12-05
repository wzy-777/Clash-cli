package control

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	var buffer bytes.Buffer
	payload := []byte(`{"id":"1","method":"daemon.ping"}`)
	if err := WriteFrame(&buffer, payload); err != nil {
		t.Fatal(err)
	}
	if size := binary.LittleEndian.Uint32(buffer.Bytes()[:4]); size != uint32(len(payload)) {
		t.Fatalf("header size = %d, want %d", size, len(payload))
	}
	frame, err := ReadFrame(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(frame, payload) {
		t.Fatalf("frame = %q", frame)
	}
}

func TestFrameRejectsOversized(t *testing.T) {
	header := make([]byte, 4)
	binary.LittleEndian.PutUint32(header, MaxFrameSize+1)
	if _, err := ReadFrame(bytes.NewReader(header)); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("read error = %v", err)
	}
	if err := WriteFrame(io.Discard, make([]byte, MaxFrameSize+1)); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("write error = %v", err)
	}
}

func TestReadFrameAtLimit(t *testing.T) {
	header := make([]byte, 4)
	binary.LittleEndian.PutUint32(header, MaxFrameSize)
	frame, err := ReadFrame(io.MultiReader(bytes.NewReader(header), zeroReader{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(frame) != MaxFrameSize {
		t.Fatalf("frame size = %d, want %d", len(frame), MaxFrameSize)
	}
}

func TestReadFrameTruncated(t *testing.T) {
	header := make([]byte, 4)
	binary.LittleEndian.PutUint32(header, 16)
	_, err := ReadFrame(bytes.NewReader(append(header, []byte("short")...)))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("error = %v", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(payload []byte) (int, error) {
	clear(payload)
	return len(payload), nil
}
