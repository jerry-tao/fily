package video

import (
	"errors"
	"os"
	"sync"
)

var ErrChunkAborted = errors.New("transcode chunk aborted")

type tsChunk struct {
	id       int
	duration float64
	done     chan bool
	doneOnce sync.Once
	path     string
	err      error
}

func (c *tsChunk) finish(path string, err error) {
	c.doneOnce.Do(func() {
		c.path = path
		c.err = err
		close(c.done)
	})
}

// Each playback request owns its file offset and can close independently.
func (c *tsChunk) open() (*os.File, error) {
	<-c.done
	if c.err != nil {
		return nil, c.err
	}
	if c.path == "" {
		return nil, ErrChunkAborted
	}
	return os.Open(c.path)
}

func (c *tsChunk) destroy() {
	c.finish("", ErrChunkAborted)
	if c.path != "" {
		_ = os.Remove(c.path)
	}
}
