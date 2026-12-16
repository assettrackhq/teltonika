package server

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/assettrackhq/teltonika"
)

func photoHeader(id uint32, size uint32) []byte {
	p := make([]byte, 9)
	p[0] = teltonika.PhotoHeader
	binary.BigEndian.PutUint32(p[1:5], id)
	binary.BigEndian.PutUint32(p[5:9], size)
	return p
}

func photoData(id uint32, offset uint32, data []byte) []byte {
	p := make([]byte, 11+len(data))
	p[0] = teltonika.PhotoData
	binary.BigEndian.PutUint32(p[1:5], id)
	binary.BigEndian.PutUint32(p[5:9], offset)
	binary.BigEndian.PutUint16(p[9:11], uint16(len(data)))
	copy(p[11:], data)
	return p
}

func photoPacket(payload []byte) []byte {
	return teltonika.AppendMessage(nil, &teltonika.Message{
		Codec: teltonika.Codec12, Type: teltonika.TypePhoto, Payload: payload,
	})
}

func TestPhotoWholeStill(t *testing.T) {
	chunks := make(chan teltonika.PhotoChunk, 4)
	srv := start(t, Config{PhotoChunk: 4, OnPhotoChunk: func(_ *Session, c *teltonika.PhotoChunk) error {
		cc := *c
		cc.Data = append([]byte(nil), c.Data...)
		chunks <- cc
		return nil
	}})
	conn := login(t, srv)
	send(t, conn, photoPacket(photoHeader(9, 6)))
	expect(t, conn, teltonika.AppendPhotoRequest(nil, 9, 0, 4))
	if c := wait(t, chunks); c.ID != 9 || c.Size != 6 || c.Data != nil {
		t.Fatalf("header chunk = %+v", c)
	}

	send(t, conn, photoPacket(photoData(9, 0, []byte{0xaa, 0xbb, 0xcc, 0xdd})))
	expect(t, conn, teltonika.AppendPhotoRequest(nil, 9, 4, 2))
	if c := wait(t, chunks); c.ID != 9 || c.Offset != 0 || string(c.Data) != "\xaa\xbb\xcc\xdd" {
		t.Fatalf("first chunk = %+v", c)
	}

	send(t, conn, photoPacket(photoData(9, 4, []byte{0xee, 0xff})))
	if c := wait(t, chunks); c.ID != 9 || c.Offset != 4 || string(c.Data) != "\xee\xff" {
		t.Fatalf("second chunk = %+v", c)
	}
	silent(t, conn)
}

func TestPhotoOutOfOrder(t *testing.T) {
	chunks := make(chan teltonika.PhotoChunk, 4)
	srv := start(t, Config{PhotoChunk: 4, OnPhotoChunk: func(_ *Session, c *teltonika.PhotoChunk) error {
		cc := *c
		cc.Data = append([]byte(nil), c.Data...)
		chunks <- cc
		return nil
	}})
	conn := login(t, srv)
	send(t, conn, photoPacket(photoHeader(9, 6)))
	expect(t, conn, teltonika.AppendPhotoRequest(nil, 9, 0, 4))
	wait(t, chunks)

	send(t, conn, photoPacket(photoData(9, 2, []byte{1, 2})))
	silent(t, conn)
	select {
	case c := <-chunks:
		t.Fatalf("unexpected callback: %+v", c)
	default:
	}
}

func TestPhotoCallbackError(t *testing.T) {
	srv := start(t, Config{
		PhotoChunk: 4,
		OnPhotoChunk: func(_ *Session, _ *teltonika.PhotoChunk) error {
			return errors.New("stop")
		},
	})
	conn := login(t, srv)
	send(t, conn, photoPacket(photoHeader(9, 6)))
	silent(t, conn)
}

func TestPhotoNilCallbackReachesText(t *testing.T) {
	texts := make(chan teltonika.Message, 1)
	srv := start(t, Config{OnText: func(_ *Session, m *teltonika.Message) {
		c := *m
		c.Payload = append([]byte(nil), m.Payload...)
		texts <- c
	}})
	conn := login(t, srv)
	send(t, conn, photoPacket(photoHeader(9, 6)))
	if m := wait(t, texts); m.Type != teltonika.TypePhoto {
		t.Fatalf("text = %+v", m)
	}
}

func TestPhotoBadSubtype(t *testing.T) {
	errs := make(chan error, 1)
	srv := start(t, Config{
		OnPhotoChunk: func(_ *Session, _ *teltonika.PhotoChunk) error { return nil },
		OnBadPacket:  func(_ *Session, _ []byte, err error) { errs <- err },
	})
	conn := login(t, srv)
	send(t, conn, photoPacket([]byte{0x00}))
	if err := wait(t, errs); !errors.Is(err, teltonika.ErrCodec) {
		t.Fatalf("bad packet err = %v", err)
	}
}
