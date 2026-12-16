// Package server runs the platform side of a Teltonika tracker's TCP connection: the IMEI
// handshake, AVL packets handed to a callback and acknowledged only once it returns nil,
// and damaged packets reported without an answer, so the device sends them again.
//
// Every callback for a connection runs on that connection's own goroutine, in the order
// the packets arrived.
package server
