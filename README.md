# teltonika

[![CI](https://github.com/assettrackhq/teltonika/actions/workflows/ci.yml/badge.svg)](https://github.com/assettrackhq/teltonika/actions/workflows/ci.yml)
[![Licence](https://img.shields.io/badge/licence-Apache--2.0-blue.svg)](LICENSE)

A Teltonika protocol parser, decoder and server in Go, with no dependencies.

It decodes Codec 8, Codec 8 Extended (8E) and Codec 16 AVL data, sends Codec 12 and 14
commands, reads Codec 13 and 15 messages, over TCP and UDP, and carries the AVL ID list
(the IO parameters) of every FMB, FMC, FMM and FMU model as Teltonika publishes it: the
FMB920, FMC920, FMB130, FMC130, FMB640 and the rest. It is written for a platform that
takes telemetry off trackers for years without allocating, the way
[jt808](https://github.com/assettrackhq/jt808) does for video cameras.

**Status: being written.** The API below is the one [docs/design.md](docs/design.md)
fixes. The first tag, `v0.1.0`, is what a platform needs to take an FMB920 in over TCP and
switch its output; until it is out, nothing here is importable.

To decode a single packet by hand, paste its hex into the
[online Teltonika decoder](https://theassettrack.com/tools/teltonika-decoder/), built on
[teltonika-codec](https://github.com/assettrackhq/teltonika-codec), the TypeScript library
for Node.js and the browser.

## A Teltonika server in Go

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

5027 is the port Traccar listens on for Teltonika, so a tracker set up for a Traccar
server is pointed here by changing the host alone.

## Which codecs are covered

| Codec | ID | What it carries |
|---|---|---|
| Codec 8 | `0x08` | AVL data with one-byte IO IDs |
| Codec 8 Extended | `0x8E` | AVL data with two-byte IO IDs and variable-length values |
| Codec 16 | `0x10` | AVL data with the generation type of each record |
| Codec 7 | `0x07` | AVL data from the GH3000 and other old devices |
| Codec 12 | `0x0C` | GPRS commands and their responses; photo chunks |
| Codec 13 | `0x0D` | device messages with a timestamp |
| Codec 14 | `0x0E` | commands executed only when the IMEI matches, with ACK and nACK |
| Codec 15 | `0x0F` | FMX6 RS232 messages with a timestamp and the IMEI |

The codec is read from each packet, so a fleet that mixes them needs no configuration.
Codec 17 and DualCam's file transfer over its second connection are not covered until
they are read from captures.

## Codec 8 or Codec 8 Extended?

Codec 8 Extended. Codec 8 carries one-byte IO IDs, so a tracker set to it silently drops
every IO ID above 255; Codec 8 Extended carries two-byte IDs and variable-length values,
and the cameras on the tracker's serial port require it. The fake tracker sends 8E.

## What a Teltonika AVL packet looks like

Over TCP the tracker opens with its IMEI, a `u16` length and the digits
(`000F333536333037303432343431303133`), and the server answers `01` to accept or `00` to
refuse. Every packet after it is:

```
00000000 | u32 data length | codec ID | record count | records | record count | u32 CRC-16/IBM
```

The server answers AVL data with the record count as a `u32`, `00000002` for two records,
and the tracker deletes those records from its flash only once it has that answer. Over
UDP the IMEI rides in every datagram and the answer echoes its packet ID. The layout of
each record, field by field, is in [docs/design.md](docs/design.md#avl-data).

## Where the AVL ID list is

`teltonika/ids` holds the AVL ID list, generated from the Teltonika wiki's "Data Sending
Parameters ID" pages: for each IO ID its name, width, type, multiplier, unit and enum
values, by model, because the same ID means different things on different models. ID 25
is BLE Temperature #1 on an FMB920 and Engine Temperature on an FMB640.

```go
row, ok := ids.Lookup("FMB920", 66) // External Voltage, 2 bytes, ×0.001, V
```

## How it differs from Traccar's Teltonika decoder

Traccar's decoder is the one most trackers have been pointed at. This library chooses
differently in three places, and [docs/design.md](docs/design.md) gives the line in
Traccar for each:

- **The acknowledgement.** Traccar acknowledges inside the decoder, before anything stores
  the positions. Here it goes out only once your handler returns `nil`, so a record the
  platform failed to store stays on the tracker and comes again. Delivery is at least
  once: drop repeats by IMEI and record timestamp.
- **The CRC.** Traccar does not read it. Here a packet whose CRC or record counts do not
  match is not acknowledged and goes to `OnBadPacket` with its bytes.
- **The UDP answer.** Traccar writes the packet ID as `0000`; here it is echoed, as the
  wiki says, because the device matches the answer on it.

## Packages

| Package | What is in it |
|---|---|
| `teltonika` | CRC-16/IBM, TCP and UDP framing, AVL records in Codec 7, 8, 8 Extended and 16, the GPRS messages of Codec 12 to 15, the photo chunks of Codec 12. No sockets. |
| `teltonika/server` | The platform side: the IMEI handshake, the acknowledgement once your handler returns, the UDP packet-ID echo, commands that wait for the answer, camera stills fetched chunk by chunk, the `0xFF` keep-alive. |
| `teltonika/ids` | The AVL ID list by model. Imports nothing from the root. |
| `cmd/fake-tracker` | A tracker that does not exist: it sends its IMEI, replays a capture or drives a generated route in Codec 8 Extended, resends what is not acknowledged, and answers Codec 12 commands. It is how a platform is tried before hardware arrives. |

```bash
go run ./cmd/fake-tracker -addr 127.0.0.1:5027 -imei 356307042441013
```

## What it does not do

No naming: an IO arrives as its ID and its raw value, `ids` says what Teltonika calls it,
and whether ID 239 is `ignition` or `engine.ignition.status` is the platform's word. No
alarms: which IO raises one is the platform's decision too. No IMEI list, no store, no
database. Teltonika's own video cameras, KeepCam and ProCam, speak JT/T 808 and 1078:
they belong to [jt808](https://github.com/assettrackhq/jt808).

## Ownership of bytes

Decoding never copies. A record's variable-length IO values and a message's payload alias
the buffer the packet was read into and stay valid until the next read on that connection.
Copy what you need to keep. Records are decoded into a slice the session reuses, so a
tracker that sends the same shape of packet all day allocates nothing after the first.
Encoding is the mirror: every `Append*` writes into a slice you own and allocates only to
grow.

## Tests

Tests replay the Teltonika wiki's Codec page examples and the 61 inputs in
Traccar's decoder test, asserting the same raw values Traccar asserts. Nine of Traccar's
inputs and two of the wiki's carry a wrong CRC or a length that does not match, which
neither source checks; those are kept as tests that the packet is refused.
`conformance/` is a module of its own that decodes every valid vector with
[alim-zanibekov/teltonika](https://github.com/alim-zanibekov/teltonika), an independent
MIT implementation, and compares the records, so a disagreement between two decoders is a
failing test. It covers Codec 8, 8 Extended and 16 records and Codec 12 to 15 messages;
Codec 7 and Codec 12 photos are left out because the other library does not read them.
It is separate so that this library keeps no dependencies:

```bash
cd conformance && go test ./...
```

## Getting the data into your own software

Two routes. Run your own server on this package: it accepts the tracker's connection,
answers the handshake and hands your code records; naming, storage and alerts stay with
you. Or point the trackers at a hosted platform and read vehicles, positions and events
over an HTTP API with alert webhooks. FleetSight's Teltonika listener is being built on
this package. Both routes are laid out at https://fleetsight.app/developers/.

## Licence

Apache-2.0. See [NOTICE](NOTICE) for the sources the wire layout was read from.
