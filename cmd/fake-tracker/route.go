package main

import (
	"time"

	"github.com/assettrackhq/teltonika"
)

// The generated route drives east from Warsaw at 50 km/h with the ignition on, one record
// a second, so a console shows a moving unit without a capture.
const (
	startLat   = 522_297_000 // degrees × 10⁷
	startLon   = 210_122_000
	speedKmh   = 50
	stepLon    = 2000 // ≈14 m of longitude at this latitude, 50 km/h for one second
	idIgnition = 239
	idMovement = 240
	idExtVolts = 66 // millivolts
)

func route(records, batch int, from time.Time) [][]byte {
	var packets [][]byte
	for first := 0; first < records; first += batch {
		p := teltonika.AVL{Codec: teltonika.Codec8E}
		for i := first; i < min(first+batch, records); i++ {
			p.Records = append(p.Records, point(i, from))
		}
		packets = append(packets, teltonika.AppendAVL(nil, &p))
	}
	return packets
}

func point(i int, from time.Time) teltonika.Record {
	return teltonika.Record{
		Timestamp: uint64(from.Add(time.Duration(i) * time.Second).UnixMilli()),
		GPS: teltonika.GPS{
			Latitude:   startLat,
			Longitude:  startLon + int32(i)*stepLon,
			Altitude:   110,
			Angle:      90,
			Satellites: 9,
			Speed:      speedKmh,
		},
		IOs: []teltonika.IO{
			{ID: idIgnition, Width: 1, Value: 1},
			{ID: idMovement, Width: 1, Value: 1},
			{ID: idExtVolts, Width: 2, Value: 12_800},
		},
	}
}
