# Design

The Teltonika protocol in Go, with no dependencies: the codecs on the wire, the AVL ID
list, and the platform side of the connection. Written for a platform that takes
telemetry off FMB, FMC, FMM and FMU trackers and keeps doing it for years without
allocating, the way `github.com/assettrackhq/jt808` does for cameras.

This document is the plan the code is written against. Facts about the wire are taken
from the Teltonika wiki (the Codec page and the per-model "Data Sending Parameters ID"
pages, cached in `assettrackhq/teltonika-codec/wiki-cache`), from Traccar's decoder at
commit `6b944efba86babe9043638287845d20b07b12677`, and from flespi's public protocol
documentation. Where they disagree, the disagreement is written down next to the choice.

## What belongs here and what does not

The test for every piece: would a second platform, one that is not FleetSight, take it
unchanged? If so it lives here. If it needs to know what a fleet, a unit, a sensor or an
alarm is to someone, it lives in the platform.

Here:

- framing over TCP and UDP, CRC-16/IBM, the IMEI handshake, the acknowledgements
- AVL data: Codec 8, Codec 8 Extended, Codec 16, and Codec 7 (GH3000) for old devices
- GPRS messages: Codec 12 and Codec 14 commands and responses, Codec 13 and Codec 15
  device messages
- the AVL ID list as Teltonika publishes it: name, width, type, scale, unit, the values of
  an enum, and the models each row is true for
- a server that holds the connections, and a fake tracker that replays captures

Not here:

- which IMEIs are let in: the library asks an `Accept` function
- what an IO element means to a platform: names like `engine.ignition.status`, which IO is
  an alarm, what a fleet calls a fuel sensor
- where records go and when they are safe: the library sends the acknowledgement once the
  handler returns `nil`, and the handler decides what "stored" means
- Codec 12 photos: the library delivers the bytes of each chunk and asks for the next
  one; the platform assembles and stores the file. DualCam's own file transfer is not
  covered at all, see "Photos"

## Layout

```
doc.go            ownership of bytes, codecs and transports
crc.go            CRC-16/IBM (poly 0xA001 reflected, init 0x0000)
frame.go          TCP: preamble, length, data field, CRC; UDP: channel header, AVL header
avl.go            AVL records: Codec 7, 8, 8E, 16; GPS element; IO element groups.
                  AVL{Codec, Records []Record}; Record.Degrees() (lat, lon float64);
                  Record.IO(id) (v uint64, n int, ok bool) for a 1-, 2-, 4- or
                  8-byte value, n its width in bytes;
                  Record.NX(id) ([]byte, bool) for a variable-length one
command.go        Codec 12, 13, 14, 15: encode a command, decode a response or message
photo.go          Codec 12 type 0x0D: photo header and chunk, the chunk request
ids/              the AVL ID table, generated; lookup by model
  ids.go          Row, Table, Lookup(model, id), Scale(row, raw, length)
  table_gen.go    generated from teltonika-codec's avl-ids.json, never edited by hand
  gen/            the generator, `go generate ./ids`
server/           the platform side over TCP and UDP
  server.go       Config, New, ListenAndServe, Shutdown
  session.go      Session: IMEI(), RemoteAddr(), Command(ctx, text), Data any
  udp.go          per-IMEI state for UDP, the packet-id echo
cmd/fake-tracker  connects as a tracker and replays a capture or a generated route
conformance/      its own go.mod: the library against alim-zanibekov/teltonika (MIT) and
                  against the wiki and Traccar vectors
testdata/         captures by model, `<model>/<name>.hex` beside `<name>.json`
```

The root package holds the bytes and nothing that opens a socket. `server/` opens them.
`ids/` imports nothing from the root, so a tool that only wants the AVL ID list does not
take the decoder.

## Ownership of bytes

As in jt808: decoding never copies. A decoded record's NX values and a command response's
payload alias the buffer the packet was read into and stay valid only until the next read
on that connection. Records are decoded into a slice the caller hands in and reuses, so a
connection that sends the same shape of packet all day allocates nothing after the first.
Encoding appends into the caller's slice.

## The wire

### TCP

The first packet on a connection is the IMEI: a `u16` length, then that many ASCII digits.
`000F333536333037303432343431303133` is IMEI 356307042441013. The server answers one byte,
`0x01` to accept and `0x00` to refuse.

Every packet after it:

```
00000000 | u32 data length | data field | u32 CRC
```

The data field runs from the codec ID to the second record count. The CRC is CRC-16/IBM
over the data field, carried in the low two bytes of the last four.

A single `0xFF` byte between packets is a keep-alive some firmware sends; Traccar's frame
decoder splits it off (`TeltonikaFrameDecoder.java:36`) and answers nothing. The server
here does the same.

Framing rules, the same as Traccar's frame decoder:

- a leading `0xFF` is a one-byte keep-alive
- fewer than 12 bytes buffered: wait
- the first `u16` non-zero: an IMEI packet of `length + 2` bytes
- otherwise the `u32` at offset 4 is the data length, and the packet is `length + 12` bytes

A packet over `Config.MaxPacket` (default 32 KiB, Traccar's `MAX_FRAME_LENGTH_LARGE`)
closes the connection; a declared length is never trusted to size an allocation.

### UDP

```
u16 length | u16 packet id | u8 not usable (0x01) | u8 AVL packet id | u16 IMEI length (0x000F) | IMEI | data field
```

There is no handshake: the IMEI rides in every datagram of this shape, and `Accept` is
asked for each datagram from an address the server has not seen with that IMEI. The acknowledgement is:

```
00 05 | packet id (echoed) | 01 | AVL packet id (echoed) | u8 records accepted
```

The wiki's example answer is `0005CAFE010501`. Traccar writes the two-byte packet id as
`0000` rather than echoing it (`TeltonikaProtocolDecoder.java:695`); this library echoes
it, as the wiki says, because the device matches the answer on it.

Traccar also accepts a TCP-shaped packet (preamble of four zero bytes) over UDP
(`decodeUdp`, line 738). Such a packet carries no IMEI, so Traccar takes it only from an
address that has already sent a normal datagram (`ConnectionManager.java:143-151`), and
its test does exactly that before sending a TCP-shaped Codec 12 response (decoder test,
lines 275-281). This library does the same: the packet is accepted only from an address
already tied to an accepted IMEI, and dropped otherwise. Traccar answers its AVL data
with the UDP acknowledgement and both ids zero (lines 691-702); the right answer is not
on the wiki, so until a capture shows it, this library answers the same way.

### Acknowledgement and durability

Over TCP the answer to AVL data is the record count as a `u32`: `00000002` for two
records. The server sends it after the handler returns `nil`, and sends nothing when the
handler returns an error, so the device keeps the records and sends them again. Traccar
sends the acknowledgement inside the decoder, before anything downstream stores the
positions (`TeltonikaProtocolDecoder.java:691-703`); here the platform decides.

Delivery is therefore at least once, never exactly once. A handler that takes longer than
the device's Server Response Timeout (30 seconds on flespi's recommendation) returns `nil`
for records the device has already given up on: they arrive again, on the same connection
or on the next one, and an acknowledgement lost on the way back does the same. Records
carry no id of their own. A platform drops a repeat by the IMEI and the record's
timestamp, together with its priority and event IO ID when two records may share a
millisecond. The library keeps no store, so it does not do this itself, and the fake
tracker resends on a missing acknowledgement so a platform's tests see the repeat.

A packet whose CRC does not match is not acknowledged and is handed to `OnBadPacket` with
the bytes, so the platform can log it. Traccar does not read the CRC at all. Teltonika
devices resend an unacknowledged packet after their own timeout, so refusing a damaged
one costs a resend and keeps a corrupted record out.

That holds only if every firmware computes the CRC the way the wiki says. Five of
Traccar's inputs carry a CRC that does not match their bytes (see "Tests"), and whether
they came off devices or were edited by hand is not known. A firmware that sent a wrong
CRC would have every packet refused and resent forever, and none of its records would
arrive. So the check is confirmed against captures from live FMB and FMC trackers before
the first tag, see "Order". If a firmware family does send a wrong CRC, the check becomes
a `Decoder` switch for that family, and the packets still go to `OnBadPacket` so the
mismatch is seen.

In AVL data the record count at the head and the one at the tail must agree (the wiki
requires it); when they do not, the packet is treated as damaged. The two quantity bytes
of Codec 12, 13 and 14 are not compared: the wiki says they are ignored, or only
recommended to match.

Codec 12, 13, 14 and 15 packets are never acknowledged with a count.

### How devices hold a connection

What the devices do on the wire, from flespi's Teltonika documentation and knowledge base.
The library does not depend on any of it, but its defaults are chosen for it.

- The `0xFF` keep-alive is the device's "Network Ping" setting, one byte at most every
  300 seconds as flespi recommends. A tracker with it off sends nothing between records.
- flespi closes a silent TCP connection after 10 minutes and recommends an "Open Link
  Timeout" of at most 600 seconds and a "Server Response Timeout" of 30 seconds.
  `Config.ReadTimeout` defaults to 10 minutes for the same reason: shorter, and a parked
  tracker on a long period is cut off between records.
- A device reconnects only when it has a record to send. A platform that wants a command to
  reach a parked tracker configures periodic records with sleep off; the library cannot
  open the connection from its side.
- After a reconnect a device sends only records taken after its clock synchronised, so the
  first packet may arrive some time after the handshake.
- Codec 8 silently drops IO IDs above 255. flespi recommends Codec 8 Extended for every
  device, and reports the codec as `8` or `142`. The fake tracker sends 8E.
- A record the device stored damaged is sent again after every connection and fails the same
  way each time; only clearing the device's memory (`sdformat`) stops it. `OnBadPacket`
  sees the same bytes repeat, and a platform should say so rather than log them forever.
- The device's model is not on the wire. flespi sends `getver` on first connection to read
  it (the answer carries the hardware model, firmware and bootloader versions); a platform
  that wants model-specific `ids.Lookup` does the same with `Session.Command`.

## AVL data

### The record

| Field | Width | Notes |
| --- | --- | --- |
| Timestamp | u64 | UTC milliseconds since 1970 |
| Priority | u8 | 0 low, 1 high, 2 panic |
| Longitude | i32 | degrees × 10⁷, negative west |
| Latitude | i32 | degrees × 10⁷, negative south |
| Altitude | i16 | metres |
| Angle | u16 | degrees from north |
| Satellites | u8 | |
| Speed | u16 | km/h; 0 when the fix is invalid |
| Event IO ID | u8 / u16 | the IO that caused the record, 0 for a periodic one |
| Generation type | u8 | Codec 16 only: 0 exit, 1 entrance, 2 both, 3 reserved, 4 hysteresis, 5 on change, 6 eventual, 7 periodical |
| IO count | u8 / u16 | total, width by codec below; the groups are authoritative |
| N1, N2, N4, N8 | count, then id + value | 1, 2, 4, 8-byte values |
| NX | u16 count, then u16 id, u16 length, bytes | Codec 8 Extended only |

Widths by codec:

| | Codec 8 (0x08) | Codec 8E (0x8E) | Codec 16 (0x10) |
| --- | --- | --- | --- |
| Event IO ID | u8 | u16 | u16 |
| Total IO count | u8 | u16 | u8 |
| IO IDs | u8 | u16 | u16 |
| Group counts | u8 | u16 | u8 |
| Generation type | — | — | u8 |
| NX group | — | yes | — |

For Codec 16 the wiki contradicts itself: its field table and decoded example give the
total IO count one byte (`05 04 02` is generation type, total, N1), its comparison table
gives it two. The example wins; Traccar reads two bytes only for Codec 8E
(`TeltonikaProtocolDecoder.java:498`).

Traccar reads a 16-byte group after N8 when its `teltonika.extended` setting is on
(`TeltonikaProtocolDecoder.java:535-541`); some firmware sends it on Codec 8. This library
takes it behind `Decoder.Group16`, off by default, the same switch.

Validity: when latitude is `0x7FFFFFFF` Traccar replaces the position with the last
known one and marks it outdated, and it treats `satellites == 0` as invalid
(`TeltonikaProtocolDecoder.java:482-490`). It also sets the position invalid when IO 69
(GNSS status) is 2 or 4 (lines 223-228). The decoder here reports `Valid` as
`satellites > 0 && latitude != MaxInt32`, keeps the raw values, and leaves IO 69 to the
platform, so Traccar's FMB130 vector (three satellites, IO 69 = 2) is invalid there and
valid here. The test records that difference rather than hiding it.

### Codec 7 (GH3000)

The GH3000 and other old devices send Codec 7: a 30-bit timestamp in seconds since
2007-01-01 (`u32 & 0x3FFFFFFF + 1167609600`), a mask byte saying which parts follow, and a
location mask for float latitude and longitude, altitude, course (`u8 × 360 / 256`),
speed, satellites, cell and operator. Its IO IDs mean other things than on FMB; `ids/`
has no table for it. Read from Traccar (`TeltonikaProtocolDecoder.java:405-465`); the
wiki no longer documents it. It comes after the rest, see "Order".

## GPRS messages

```
00000000 | u32 data size | codec | u8 quantity 1 | u8 type | u32 size | [ts] [imei] payload | u8 quantity 2 | u32 CRC
```

The inner `u32 size` counts the timestamp and the IMEI when they are present: the payload
length in Codec 12, payload + 4 in 13, payload + 8 in 14, payload + 12 in 15. The decoder
checks the size covers them before it subtracts.

| Codec | Direction | Type | Extra |
| --- | --- | --- | --- |
| 12 (0x0C) | server → device command, device → server response | 0x05 command, 0x06 response | — |
| 13 (0x0D) | device → server only, never answered | 0x06 | u32 timestamp (seconds) |
| 14 (0x0E) | as 12, executed only if the IMEI matches | 0x05; answer 0x06 ACK or 0x11 nACK | 8-byte IMEI as BCD |
| 15 (0x0F) | device → server, FMX6 RS232 modes | configurable in the RS232 settings; `0x0B` in the wiki's example | u32 timestamp, 8-byte IMEI |

`setdigout 11` as Codec 12 is
`00000000000000140c01050000000c7365746469676f7574203131010000bed5`
(Traccar's `TeltonikaProtocolEncoderTest`, line 20). Traccar's decoder test also sends
Codec 13 with type `0x05` (lines 86 and 90) and its decoder ignores the type (line 666),
so the decoder here reads the type byte, exposes it raw in `Message.Type`, and does not
refuse an unexpected one. Codec 17 (COM ports in ASCII
buffered mode, with GNSS data) is out of scope until a device sends it.

### Commands

`Session.Command(ctx, text)` writes a Codec 12 packet, waits for the next Codec 12
response on that connection, and returns its payload. The wiki's order is that the device
sends its records first and takes a command once they are acknowledged, so a command is
written only after the IMEI is accepted and no AVL packet is waiting for its
acknowledgement. One command is in flight per connection; a second waits. The answer
carries no correlation id, so after a timeout the session does not send another command
until the late answer has arrived and been dropped, or the connection has closed:
otherwise the first command's answer would be read as the second's. A device that never
answers would hold the connection there for good, since it keeps sending records and the
connection never goes quiet, so the wait for a late answer is bounded by
`Config.LateAnswer` (default 60 seconds). When it runs out the server closes the
connection: the device reconnects with its next record, and the new session starts with
no answer outstanding. Commands waiting behind the lost one return `ErrClosed`.
`CommandIMEI` sends Codec 14 and returns `ErrWrongIMEI` on a nACK.

The command text is the device's own SMS/GPRS command set (`setdigout`, `getparam`,
`setparam`, `getinfo`, `getgps`, `cpureset` …). The library names none of them: which
text a platform sends for "cut the engine" is the platform's choice. Traccar sends
`setdigout 1` and `setdigout 0` for its engine stop and resume, and sends a custom
command as raw bytes when it is a non-empty, even-length run of hex digits
(`(\p{XDigit}{2})+`, `TeltonikaProtocolEncoder.java:57-61`): `ABCD` goes as two bytes,
`ABC` as text.

### Photos

Some firmware sends camera stills over Codec 12 type 0x0D (Traccar,
`TeltonikaProtocolDecoder.java:122-148`):

- subtype `0x01`, the header: `u32` photo id, `i32` size
- subtype `0x02`, a chunk: `u32` photo id, `i32` offset, `u16` length, bytes

The server asks for each chunk itself with a request packet
`0C 01 0D 0000000B 02 <id u32> <offset u32> <size u16> 01` (Traccar uses 2048-byte
chunks) and hands each chunk to `OnPhotoChunk`; the platform caps the size and writes the
file. DualCam's own file transfer over a second connection is a separate protocol and is
not covered until it is read from captures.

flespi documents the cameras that use this path (DualCam, DashCam, ADAS and DSM on FMB125,
FMC125, FMB225, FMC225, FMB640, FMC640 and FMC650): photos and clips of up to 30 seconds
on request, no live stream, camera channels `1` front, `2` rear, `3` both, `4` DSM and
`5` ADAS, slow because the camera hangs off the tracker's serial port, and Codec 8 Extended
required. Teltonika's own video cameras (KeepCam, ProCam) speak JT/T 808 and 1078 instead,
so they belong to `github.com/assettrackhq/jt808`, not here.

## The AVL ID table

Generated from `avl-ids.json` in `teltonika-codec`, which is built from the wiki pages:
2,549 rows over 1,948 distinct IDs. 549 IDs appear on more than one row, and the same ID
can mean different things on different models, so a lookup always takes the model:

```go
row, ok := ids.Lookup("FMB920", 66) // External Voltage, 2 bytes, ×0.001, V
```

A row carries `Name`, `Bytes`, `Type` (`Unsigned`, `Signed`, `HEX`, `ASCII`), `Min`,
`Max`, `Multiplier`, `Unit`, `Values` (the enum labels) and `Group`. `ids.Scale` applies
the multiplier. The names are Teltonika's ("External Voltage", "Total Odometer"); a
platform maps them to its own.

Lookup with an empty or unknown model returns a row only when every row for that ID
agrees on name, width, type and scale, and `ok == false` otherwise: ID 22 is BLE Battery
#3 on some models and Data Mode on others with the same width, so width alone is not
enough.

The source is not clean, and the generator refuses it rather than guessing: expanding the
model lists gives 145 `(model, ID)` pairs with more than one row (FMB110 ID 6 in V and in
mV, FMB640 ID 141 signed and unsigned, TFT100 ID 815 one byte and eight), three rows have
a type outside the four, and some model names are scraping debris (`[Expand]`,
`FMC650,`). Each conflict is resolved by hand in an overrides file the generator reads,
with the wiki page it was checked against, or the row is left out. Traccar instead
gates its own handlers by model regex (`FM[B-Z]...|MTB100|MSP500`, `FM.6..`, `T.T...`,
`(FT[A-Z]|AT[CM])\d{3}`) and falls back to `io<id>`; the regexes are a useful check on
which family a model belongs to, and `ids.Family(model)` uses the same ones.

The table holds what Teltonika publishes. Traccar's handlers are a second reading, and
where they differ the published row wins and the difference is a test:

| ID | Published (avl-ids.json) | Traccar |
| --- | --- | --- |
| 25 | BLE Temperature #1 ×0.01 on FMB/FMC; Engine Temperature ×0.1 on FM6 (FMB640, FMC640, FMC650, FMM640, FMM650) | `bleTemp1` ×0.01 for every model |
| 70 | Geofence zone 11 on FMB; PCB Temperature ×0.1 on FM6 | device temperature ×0.1 on FT/AT |
| 86, 88 | BLE Humidity #1 and Geofence zone 12 on FMB; Engine Total Fuel Used and Engine Speed on FM6 | not read |
| 701–704 | BLE Temperature on FMC640, FMC650, FMM640, FMM650, two bytes ×0.01 (×0.1 for a one-byte sensor, per the FMC650 page) | ×0.1 |
| 800 | Extended External Voltage, four bytes, TFT100 only | external voltage on FT/AT |
| 195 + 196 | | driver id, 16 bytes over two IDs, FM6 |

The width-dependent scale of 701–704 is why a row's multiplier can depend on the value's
length, and `ids.Scale` takes the length. The length is the one the record carried, which
is why `Record.IO` returns it beside the value: the same ID can arrive one byte wide from
one sensor and two from another, and a `Signed` row is sign-extended from that width, so
`0xFB5D` read as two bytes is −1187 and read as eight is 64349.

The ID 78 iButton value is read little-endian and written as 16 hex digits
(`readLongLE`, `%016X`); `ids` marks such rows so the value comes out the way the key
reads on the fob.

## Server

```go
srv := server.New(server.Config{
    TCP:     ":5027",
    UDP:     ":5027",
    Accept:  func(imei string, addr net.Addr) bool { ... },
    OnOpen:  func(s *server.Session) { ... },
    OnAVL:   func(s *server.Session, p *teltonika.AVL) error { ... }, // nil → ACK
    OnText:  func(s *server.Session, m *teltonika.Message) { ... },    // Codec 13 / 15, unsolicited 12
    OnPhotoChunk: func(s *server.Session, c *teltonika.PhotoChunk) error { ... },
    OnBadPacket:  func(s *server.Session, raw []byte, err error) { ... },
    OnClose: func(s *server.Session, err error) { ... },
})
```

5027 is the port Traccar listens on for Teltonika (`ProtocolConfig.java:334`), so a
tracker configured for a Traccar server can be pointed here without a new SMS.

A refused IMEI over TCP gets `0x00` and the connection is closed by the server; Traccar
replies `0x00` but leaves the connection to time out. Closing it frees the slot and the
device retries on its own schedule.

Read and write deadlines, the wait for a late command answer, the maximum packet and the
number of connections are all in `Config`. `Session.Data` is the platform's, as in jt808.

## Fake tracker

`cmd/fake-tracker` connects to an address as an IMEI, sends a capture from `testdata/`
or a generated route in Codec 8E, reports the acknowledgements, resends a packet whose
acknowledgement does not come, and answers Codec 12 commands with a canned response. It
is how the platform's tests and a local console see a Teltonika device without one on
the desk.

## Tests

- The examples on the wiki's Codec page for every codec here, decoded field for field:
  the set `teltonika-codec` tests in `test/fixtures.ts`, plus the Codec 15 example that
  set lacks. Two of the wiki's examples are malformed and are kept as rejection tests:
  the Codec 16 UDP example declares 347 bytes and carries 72, and the Codec 14 nACK
  carries CRC `32AC` where the bytes give `635E`.
- Traccar's `TeltonikaProtocolDecoderTest`: 61 inputs, 57 distinct (Codec 8: 21, 8E: 18,
  12: 8, 13: 3, 16: 3, 7: 3, IMEI 2, keep-alive 2, UDP 1). Hex strings are facts, not
  code; `NOTICE` names the source. Nine of them fail this library's checks, because
  Traccar reads neither the CRC nor the length: a wrong CRC at lines 86, 110, 119, 261
  and 264, a declared length that does not match at 143, 163, 175 and 192, and the photo
  header at 261 is five bytes where the layout needs nine. Those originals are rejection
  tests; where the record inside is worth decoding, a corrected copy sits beside the
  original under its own name. Where Traccar asserts a value (location of the FMB130 8E
  vector at line 209, `eyeTemp1 = -11.87` at 213, `power = 12.873` on FTC880 at 230),
  the raw integer is asserted here (`0xFB5D` = −1187, `0x3249` = 12873), and the scaled
  value separately.
- `conformance/` decodes with `alim-zanibekov/teltonika` every valid vector of a codec both
  libraries support and compares records, so a disagreement between two independent
  decoders is a failing test: Codec 8, 8 Extended and 16 records, Codec 12 to 15
  messages. Codec 7, Codec 12 photos and Codec 13 with a type other than 0x06 are not
  read by the other library.
- Fuzzing over the TCP framer, the record decoder and the UDP header: no panic, no
  allocation sized by a declared length.

## Order

1. CRC, TCP framing, Codec 8 / 8E / 16 records, the wiki vectors.
2. `ids/` and its generator.
3. `server/` over TCP with the handshake and the acknowledgement; `cmd/fake-tracker`;
   captures from live FMB and FMC trackers in `testdata/`, every packet's CRC checked.
4. Codec 12 / 14 commands with `Session.Command`; Codec 13 / 15 messages.
5. UDP.
6. Traccar's vectors and `conformance/`; fuzzing.
7. Codec 12 photos; Codec 7.

The first tag (`v0.1.0`) is after step 4: what FleetSight's gateway needs to take a
FMB920 in over TCP and switch its output.
