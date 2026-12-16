// Package teltonika implements the protocol Teltonika trackers speak, as data: the TCP
// and UDP framing, the IMEI handshake, AVL records in Codec 7, 8, 8 Extended and 16, and
// the GPRS messages of Codec 12, 13, 14 and 15.
//
// The package is being written against docs/design.md; nothing here is usable before
// v0.1.0.
//
// Nothing here opens a socket. Subpackage server runs the platform side of the
// connection, and ids holds the AVL ID list as Teltonika publishes it, by model.
//
// # Ownership of bytes
//
// Decoding never copies. A decoded record's variable-length IO values, and a message's
// payload, alias the buffer the packet was read into, and stay valid only until the next
// read on that connection. Keep anything you need past that point by copying it. Records
// are decoded into a slice the caller hands in, so a connection that sends the same shape
// of packet all day allocates nothing after the first. Every Append* function writes into
// the caller's slice and allocates only when it has to grow.
//
// # Codecs
//
// Codec 8 carries one-byte IO IDs and drops every ID above 255 on the device side; Codec
// 8 Extended carries two-byte IDs and variable-length values, and is what a tracker
// should be configured to send. Codec 16 adds the generation type of each record.
package teltonika
