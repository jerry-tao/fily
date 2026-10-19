package eventbus

import (
	"sync"
)

var (
	subscribers = make(map[string][]func(...interface{}))
	m           sync.RWMutex
)

func Register(event string, callback func(...interface{})) {
	m.Lock()
	defer m.Unlock()

	subscribers[event] = append(subscribers[event], callback)
}

func Emit(event string, args ...interface{}) {
	m.RLock()
	callbacks := subscribers[event]
	m.RUnlock()

	for _, callback := range callbacks {
		callback(args...)
	}
}
