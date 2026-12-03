package server

import (
	"net"
	"sync"
	"time"
)

// fullRetry is how often a full listener calls full again while it waits.
const fullRetry = 100 * time.Millisecond

// LimitListener accepts at most most connections at once. Over it, Accept
// waits for one to close, so new clients wait in the kernel's accept queue
// instead of being refused; full (may be nil) is called while it waits, every
// fullRetry, to close idle keep-alive connections.
func LimitListener(listener net.Listener, most int, full func()) net.Listener {
	return &limitListener{Listener: listener, slots: make(chan struct{}, most), full: full, done: make(chan struct{})}
}

type limitListener struct {
	net.Listener

	slots     chan struct{}
	full      func()
	done      chan struct{}
	closeOnce sync.Once
}

func (listener *limitListener) Accept() (net.Conn, error) {
	select {
	case listener.slots <- struct{}{}:
	default:
		if err := listener.waitForSlot(); err != nil {
			return nil, err
		}
	}

	conn, err := listener.Listener.Accept()

	if err != nil {
		<-listener.slots

		return nil, err
	}

	return &limitConn{Conn: conn, release: func() { <-listener.slots }}, nil
}

// waitForSlot calls full until a slot frees: a connection busy at the first
// call turns idle later, and only another call closes it.
func (listener *limitListener) waitForSlot() error {
	ticker := time.NewTicker(fullRetry)

	defer ticker.Stop()

	for {
		if listener.full != nil {
			listener.full()
		}

		select {
		case listener.slots <- struct{}{}:
			return nil
		case <-listener.done:
			return net.ErrClosed
		case <-ticker.C:
		}
	}
}

func (listener *limitListener) Close() error {
	listener.closeOnce.Do(func() { close(listener.done) })

	return listener.Listener.Close()
}

// limitConn frees its slot at the first Close.
type limitConn struct {
	net.Conn

	release   func()
	closeOnce sync.Once
}

func (conn *limitConn) Close() error {
	err := conn.Conn.Close()

	conn.closeOnce.Do(conn.release)

	return err
}
