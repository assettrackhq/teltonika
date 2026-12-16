# Contributing

This library is written against real devices, so the most useful thing you can send is
bytes.

## What helps most

- **A packet the library gets wrong.** The hex of the whole packet, the device model and
  firmware, and what you expected to come out. One packet is enough to write a test from.
- **A codec or an AVL ID that is not covered yet.** Same thing: the hex, plus the page of
  the Teltonika wiki it is described on if you have it to hand.
- **A device that disagrees with the wiki.** Firmware deviates. If yours deviates in a
  way that matters, show the bytes and we will work out whether it belongs in the parser
  or in the AVL ID table for that model.

A request with no bytes in it is hard to act on, and will wait.

## Rules of the house

- **The library has no dependencies and never will.** `go.sum` must not appear in the root
  module; CI fails if it does. Anything that needs an external package goes into
  `conformance/`, which is a separate module for exactly that reason.
- **Decoding does not allocate.** Decoded fields alias the read buffer. If a change has to
  copy, say why in the commit.
- **A fix comes with a test that fails without it.**

## Before opening a pull request

```bash
gofmt -l .
go vet ./...
go test ./...
```

CI runs the same commands. Once `cmd/` and `conformance/` exist, `go build ./cmd/...` and
`cd conformance && go test ./...` join them.

## Licence

Apache-2.0, and there is no CLA: opening a pull request contributes the change under the
licence of the project, as section 5 of Apache-2.0 says.

## What to expect

This is maintained alongside a product rather than as a project of its own. Issues with a
frame in them get read first; the rest may sit for a while.
