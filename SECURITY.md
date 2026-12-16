# Security

## What counts

This library reads bytes that arrive over the public internet from devices nobody
controls — a tracker on a truck, or anything that can open a socket and pretend to be one.
The decoder is an exposed surface, so the following are vulnerabilities rather than bugs:

- a panic on any input: index out of range, slice bounds, nil dereference
- an allocation or a loop that a short or malformed frame can drive unbounded
- a read that escapes the frame it came with, or hands back another connection's bytes
- an authentication or registration path that accepts an IMEI it should not

The fake tracker under `cmd/` is a development tool, and is out of scope.

## Reporting

Use GitHub's private vulnerability reporting:
<https://github.com/assettrackhq/teltonika/security/advisories/new>. The report stays private
until an advisory is published, and it stays attached to the code.

Send the frame. The hex matters more than the description. Expect a first reply within a
few working days.

Please do not open a public issue for something that crashes a server.
