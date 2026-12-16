package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"github.com/assettrackhq/teltonika"
)

// readCapture reads one hex packet per line; blank lines and lines starting with # are
// skipped. Only AVL packets are kept, so a capture that also holds the IMEI and the
// server's side can be replayed as it was recorded.
func readCapture(path string) ([][]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var packets [][]byte
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		pkt, err := hex.DecodeString(text)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		kind, _, _, err := teltonika.Split(pkt, 0)
		if err != nil || kind != teltonika.KindData {
			continue
		}
		data, err := teltonika.Data(pkt)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		switch data[0] {
		case teltonika.Codec8, teltonika.Codec8E, teltonika.Codec16:
			if data[1] == 0 {
				return nil, fmt.Errorf("%s:%d: a packet of zero records", path, line)
			}
			packets = append(packets, pkt)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(packets) == 0 {
		return nil, fmt.Errorf("%s: no AVL packets", path)
	}
	return packets, nil
}
