package music

import (
	"crypto/md5"
	"encoding/binary"
	"hash/crc32"
)

// silentAPE builds a single Monkey's Audio 3.99 frame without an external APE
// encoder. The two-channel silence flag lets the decoder reconstruct all PCM.
func silentAPE() []byte {
	const (
		samples    = 15360 // 160 ms at 96 kHz, spanning the CUE split at 80 ms
		descriptor = 52
		header     = 24
		seek       = 4
		frame      = 16
		start      = descriptor + header + seek
	)
	data := make([]byte, start+frame)
	le := binary.LittleEndian
	copy(data, "MAC ")
	le.PutUint16(data[4:], 3990)
	le.PutUint32(data[8:], descriptor)
	le.PutUint32(data[12:], header)
	le.PutUint32(data[16:], seek)
	le.PutUint32(data[24:], frame)

	h := data[descriptor:start]
	le.PutUint16(h, 2000)      // normal compression
	le.PutUint16(h[2:], 32)    // synthesize the WAV header
	le.PutUint32(h[4:], 73728) // blocks per full frame
	le.PutUint32(h[8:], samples)
	le.PutUint32(h[12:], 1)
	le.PutUint16(h[16:], 24)
	le.PutUint16(h[18:], 2)
	le.PutUint32(h[20:], 96000)
	le.PutUint32(h[header:], start)

	// The high bit of the checksum signals a following frame-flags word.
	crc := crc32.ChecksumIEEE(make([]byte, samples*2*3))
	le.PutUint32(data[start:], crc>>1|1<<31)
	le.PutUint32(data[start+4:], 3) // both channels silent

	// The APE descriptor requires MD5 over frame data, header and seek table.
	digest := md5.New()
	digest.Write(data[start:])
	digest.Write(h)
	copy(data[36:descriptor], digest.Sum(nil))
	return data
}
