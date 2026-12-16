package teltonika

// CRC16 returns the CRC-16/IBM (CRC-16/ARC) of b: reflected polynomial 0xA001,
// initial value zero, no final xor.
func CRC16(b []byte) uint16 {
	var crc uint16
	for _, c := range b {
		crc ^= uint16(c)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}
