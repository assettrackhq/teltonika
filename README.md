# teltonika

[![Go Reference](https://pkg.go.dev/badge/github.com/assettrackhq/teltonika.svg)](https://pkg.go.dev/github.com/assettrackhq/teltonika)
[![CI](https://github.com/assettrackhq/teltonika/actions/workflows/ci.yml/badge.svg)](https://github.com/assettrackhq/teltonika/actions/workflows/ci.yml)
[![Licence](https://img.shields.io/badge/licence-Apache--2.0-blue.svg)](LICENSE)

The Teltonika tracker protocol in Go, with no dependencies.

Codec 8, Codec 8 Extended and Codec 16 AVL data, Codec 12 and 14 commands, Codec 13 and
15 device messages, over TCP and UDP, and the AVL ID list of every FMB, FMC, FMM and FMU
model as Teltonika publishes it. Written for a platform that takes telemetry off
trackers and keeps doing it for years without allocating, the way
[jt808](https://github.com/assettrackhq/jt808) does for cameras.

**Status: being written.** The API below is the one [docs/design.md](docs/design.md)
fixes, and the first tag, `v0.1.0`, is what a platform needs to take an FMB920 in over TCP
and switch its output. Until then nothing here is importable.

```bash
go get github.com/assettrackhq/teltonika
```

```go
srv := server.New(server.Config{
    TCP:    ":5027",
    Accept: func(imei string, addr net.Addr) bool { return fleet.Has(imei) },
    OnAVL: func(s *server.Session, p *teltonika.AVL) error {
        for _, r := range p.Records {
            lat, lon := r.Degrees()
            ignition, _, _ := r.IO(239)
            log.Printf("%s at %f,%f, ignition %d", s.IMEI(), lat, lon, ignition)
        }
        return store(p) // the tracker gets its acknowledgement only when this is nil
    },
})
log.Fatal(srv.ListenAndServe())
```

## Packages

| Package | What is in it |
|---|---|
| `teltonika` | CRC-16/IBM, TCP and UDP framing, AVL records in Codec 7, 8, 8 Extended and 16, the GPRS messages of Codec 12 to 15, the photo chunks of Codec 12. No sockets. |
| `teltonika/server` | The platform side: the IMEI handshake, the acknowledgement once your handler returns, the UDP packet-id echo, commands that wait for the answer, the keep-alive byte. |
| `teltonika/ids` | The AVL ID list, generated from the Teltonika wiki: name, width, type, multiplier, unit and enum values for each ID, by model, because the same ID can mean different things on different models. Imports nothing from the root. |

## Commands

| Command | What it is for |
|---|---|
| `cmd/fake-tracker` | A tracker that does not exist: it sends its IMEI, replays a capture or drives a generated route in Codec 8 Extended, reports the acknowledgements it gets, and answers Codec 12 commands. It is how a platform is tried before hardware arrives. |

```bash
go run ./cmd/fake-tracker -addr 127.0.0.1:5027 -imei 356307042441013
```

## What it does not do

No naming: an IO arrives as its ID and its raw value, `ids` says what Teltonika calls it,
and whether ID 239 is `ignition` or `engine.ignition.status` is the platform's word. No
alarms: which IO raises one is the platform's decision too. No IMEI list, no store, no
database. No DualCam file transfer over its second connection, and no Codec 17, until
they are read from captures. Teltonika's own video cameras, KeepCam and ProCam, speak
JT/T 808 and 1078: they belong to [jt808](https://github.com/assettrackhq/jt808).

Covered: the IMEI packet and its `0x01` / `0x00` answer, the TCP data packet and its
record-count acknowledgement, the UDP channel and AVL headers and their acknowledgement,
the `0xFF` keep-alive, Codec 7, 8, 8 Extended (`0x8E`) and 16 (`0x10`) records, Codec 12
(`0x0C`) commands and responses, Codec 13 (`0x0D`), 14 (`0x0E`) with its ACK and nACK, 15
(`0x0F`), and the Codec 12 type `0x0D` photo header, chunk and chunk request.

## Ownership of bytes

Decoding never copies. A record's variable-length IO values and a message's payload alias
the buffer the packet was read into and stay valid until the next read on that connection.
Copy what you need to keep. Records are decoded into a slice the session reuses, so a
tracker that sends the same shape of packet all day allocates nothing after the first.
Encoding is the mirror: every `Append*` writes into a slice you own and allocates only to
grow.

## Correctness

The acknowledgement is the one place a Teltonika record can be lost: the tracker keeps
its records on flash until it is acknowledged and deletes them after. So the server sends
it only once your handler has returned `nil`, never for a packet whose CRC or record counts
do not match, and a damaged packet goes to `OnBadPacket` with its bytes. Traccar, the
implementation most trackers have been pointed at, acknowledges before anything stores
the positions and does not read the CRC; [docs/design.md](docs/design.md) lists every
place this library chooses differently, with the line in Traccar it differs from.

Tests will replay the Teltonika wiki's Codec page examples and the 61 inputs in
Traccar's decoder test, asserting the same raw values Traccar asserts. Nine of Traccar's
inputs and two of the wiki's carry a wrong CRC or a length that does not match, which
neither source checks; those are kept as tests that the packet is refused.
`conformance/` will be a module of its own that decodes every valid vector with
[alim-zanibekov/teltonika](https://github.com/alim-zanibekov/teltonika), an independent
MIT implementation, and compares the records, so a disagreement between two decoders is a
failing test. It is separate so that this library keeps no dependencies:

```bash
cd conformance && go test ./...
```

## Codecs

Codec 8 carries one-byte IO IDs, and a tracker set to Codec 8 silently drops every ID
above 255; Codec 8 Extended carries two-byte IDs and variable-length values, and is what a
tracker should be configured to send. Codec 16 adds the generation type of each record.
The codec is read from each packet, so a fleet that mixes them needs no configuration.

## Getting the data into your own software

Two routes. Run your own server on this package: it accepts the tracker's connection,
answers the handshake and hands your code records; naming, storage and alerts stay with
you. Or point the trackers at a hosted gateway and read vehicles, positions and events
over an HTTP API with alert webhooks. FleetSight's gateway is built on this package. Both
routes are laid out at https://fleetsight.app/developers/.

## Licence

Apache-2.0. See [NOTICE](NOTICE) for the sources the wire layout was read from.
