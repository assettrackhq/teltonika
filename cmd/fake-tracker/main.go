// Command fake-tracker connects to a server as a Teltonika device, sends records from a
// capture or a generated route in Codec 8 Extended, resends a packet whose acknowledgement
// does not come, and answers Codec 12 and 14 commands with a canned response.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"
)

func main() {
	var (
		addr     = flag.String("addr", "127.0.0.1:5027", "server address")
		imei     = flag.String("imei", "356307042441013", "IMEI to log in as")
		capture  = flag.String("capture", "", "file of hex packets, one per line; empty sends a generated route")
		records  = flag.Int("records", 10, "records in the generated route")
		batch    = flag.Int("batch", 1, "records per packet in the generated route")
		interval = flag.Duration("interval", time.Second, "pause between packets")
		wait     = flag.Duration("ack-timeout", 5*time.Second, "how long to wait for an acknowledgement")
		tries    = flag.Int("tries", 3, "sends of one packet before giving up")
		answer   = flag.String("answer", "OK", "text answered to every command")
		linger   = flag.Duration("linger", 0, "how long to stay connected after the last packet, answering commands")
	)
	flag.Parse()

	packets, err := load(*capture, *records, *batch, time.Now())
	if err != nil {
		log.Fatal(err)
	}
	t, err := dial(*addr, *imei, *answer, os.Stdout)
	if err != nil {
		log.Fatal(err)
	}
	defer t.close()
	for i, pkt := range packets {
		if err := t.send(pkt, *wait, *tries); err != nil {
			log.Fatalf("packet %d: %v", i+1, err)
		}
		if i < len(packets)-1 {
			time.Sleep(*interval)
		}
	}
	fmt.Fprintf(os.Stdout, "sent %d packets\n", len(packets))
	time.Sleep(*linger)
}

func load(capture string, records, batch int, from time.Time) ([][]byte, error) {
	if capture != "" {
		return readCapture(capture)
	}
	if records < 1 || batch < 1 {
		return nil, fmt.Errorf("records and batch must be at least 1")
	}
	return route(records, batch, from), nil
}
