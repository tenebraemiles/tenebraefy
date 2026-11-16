package engine

import (
	"sync"

	"github.com/devgianlu/go-librespot/daemon"
)

// eventQueueSize is how many player events may be pending before the oldest
// are dropped. The daemon emits from its player loop, which must never block
// on a slow consumer.
const eventQueueSize = 128

// bridge is an in-process daemon.ApiServer: instead of serving HTTP it hands
// requests from the engine to the daemon and events from the daemon to the
// engine over channels.
type bridge struct {
	requests chan daemon.ApiRequest
	events   chan *daemon.ApiEvent
	authCode chan *daemon.ApiDeviceAuth

	closeOnce sync.Once
	closed    chan struct{}
}

func newBridge() *bridge {
	return &bridge{
		requests: make(chan daemon.ApiRequest),
		events:   make(chan *daemon.ApiEvent, eventQueueSize),
		authCode: make(chan *daemon.ApiDeviceAuth, 1),
		closed:   make(chan struct{}),
	}
}

func (b *bridge) Emit(ev *daemon.ApiEvent) {
	sendLatest(b.events, ev)
}

func (b *bridge) Receive() <-chan daemon.ApiRequest {
	return b.requests
}

func (b *bridge) SetAuthCode(auth *daemon.ApiDeviceAuth) {
	sendLatest(b.authCode, auth)
}

func (b *bridge) Close() error {
	b.closeOnce.Do(func() { close(b.closed) })
	return nil
}

// sendLatest queues v without blocking, discarding the oldest queued value
// when ch is full: a consumer that fell behind is better served by the
// current state than by a stale backlog.
func sendLatest[T any](ch chan T, v T) {
	for range 2 {
		select {
		case ch <- v:
			return
		default:
		}

		select {
		case <-ch:
		default:
		}
	}
}
