package main

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/assettrackhq/teltonika"
)

// read takes what the server sends: a four-byte acknowledgement, or a GPRS packet whose
// first four bytes are the zero preamble. A zero acknowledgement would read the same as a
// preamble, which is why the tracker never sends a packet of zero records.
func (t *tracker) read() error {
	head := make([]byte, 4)
	for {
		if _, err := io.ReadFull(t.conn, head); err != nil {
			return err
		}
		if n := binary.BigEndian.Uint32(head); n != 0 {
			t.acks <- n
			continue
		}
		pkt, err := t.readPacket(head)
		if err != nil {
			return err
		}
		if err := t.command(pkt); err != nil {
			return err
		}
	}
}

// readPacket reads the rest of a packet whose preamble is already in head.
func (t *tracker) readPacket(head []byte) ([]byte, error) {
	size := make([]byte, 4)
	if _, err := io.ReadFull(t.conn, size); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(size)
	if n > 32<<10 {
		return nil, teltonika.ErrTooBig
	}
	pkt := make([]byte, 8+int(n)+4)
	copy(pkt, head)
	copy(pkt[4:], size)
	if _, err := io.ReadFull(t.conn, pkt[8:]); err != nil {
		return nil, err
	}
	return pkt, nil
}

// command answers a Codec 12 or 14 command with the canned text; a Codec 14 command for
// another IMEI gets the nACK a device sends.
func (t *tracker) command(pkt []byte) error {
	data, err := teltonika.Data(pkt)
	if err != nil {
		fmt.Fprintf(t.out, "bad packet from server: %v\n", err)
		return nil
	}
	var m teltonika.Message
	if err := teltonika.DecodeMessage(&m, data); err != nil || m.Type != teltonika.TypeCommand {
		fmt.Fprintf(t.out, "ignored packet from server: codec 0x%02X\n", data[0])
		return nil
	}
	reply := teltonika.Message{Codec: m.Codec, Type: teltonika.TypeResponse, IMEI: m.IMEI, Payload: []byte(t.answer)}
	if m.Codec == teltonika.Codec14 {
		if imei, err := teltonika.UnpackIMEI(m.IMEI); err != nil || imei != t.imei {
			reply.Type, reply.Payload = teltonika.TypeNACK, nil
		}
	}
	fmt.Fprintf(t.out, "command %q, answered\n", m.Payload)
	return t.write(teltonika.AppendMessage(nil, &reply))
}
