package video

import "os"

type tsChunk struct {
	id       int
	duration float64
	done     chan bool
	path     string
}

// Each playback request owns its file offset and can close independently.
func (c *tsChunk) open() (*os.File, error) {
	<-c.done
	return os.Open(c.path)
}

func (c *tsChunk) destroy() {
	_ = os.Remove(c.path)
}
