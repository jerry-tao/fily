package eventbus

import (
	"testing"
)

func TestRegisterAddsCallbackToEvent(t *testing.T) {
	subscribers = make(map[string][]func(...interface{}))

	event := "test-event"
	callback := func(args ...interface{}) {}

	Register(event, callback)

	m.RLock()
	defer m.RUnlock()
	if len(subscribers[event]) != 1 {
		t.Errorf("expected 1 callback, got %d", len(subscribers[event]))
	}
}

func TestEmitCallsAllCallbacks(t *testing.T) {
	subscribers = make(map[string][]func(...interface{}))

	event := "test-event"
	called := 0
	callback := func(args ...interface{}) { called++ }

	Register(event, callback)
	Register(event, callback)

	Emit(event)

	if called != 2 {
		t.Errorf("expected 2 callbacks to be called, got %d", called)
	}
}

func TestEmitWithNoSubscribers(t *testing.T) {
	subscribers = make(map[string][]func(...interface{}))

	event := "test-event"

	Emit(event)
	// No assertion needed, just ensure no panic
}

func TestRegisterMultipleEvents(t *testing.T) {
	subscribers = make(map[string][]func(...interface{}))

	event1 := "test-event-1"
	event2 := "test-event-2"
	callback1 := func(args ...interface{}) {}
	callback2 := func(args ...interface{}) {}

	Register(event1, callback1)
	Register(event2, callback2)

	m.RLock()
	defer m.RUnlock()
	if len(subscribers[event1]) != 1 {
		t.Errorf("expected 1 callback for event1, got %d", len(subscribers[event1]))
	}
	if len(subscribers[event2]) != 1 {
		t.Errorf("expected 1 callback for event2, got %d", len(subscribers[event2]))
	}
}

func TestEmitWithArguments(t *testing.T) {
	subscribers = make(map[string][]func(...interface{}))

	event := "test-event"
	var receivedArgs []interface{}
	callback := func(args ...interface{}) { receivedArgs = args }

	Register(event, callback)

	Emit(event, 1, "test", true)

	if len(receivedArgs) != 3 {
		t.Errorf("expected 3 arguments, got %d", len(receivedArgs))
	}
	if receivedArgs[0] != 1 || receivedArgs[1] != "test" || receivedArgs[2] != true {
		t.Errorf("unexpected arguments received: %v", receivedArgs)
	}
}
