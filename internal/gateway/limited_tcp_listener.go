package gateway

import (
	"net"
	"sync"
)

// limitedTCPListener bounds the number of connections delivered
// to a service before the service creates connection workers.
//
// Closing the listener interrupts both capacity waits and
// underlying Accept calls. Accepted connections remain owned
// by the service until their Close method is called.
type limitedTCPListener struct {
	net.Listener

	slots     chan struct{}
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// newLimitedTCPListener requires a validated positive limit.
func newLimitedTCPListener(
	listener net.Listener,
	limit int,
) *limitedTCPListener {
	return &limitedTCPListener{
		Listener: listener,
		slots:    make(chan struct{}, limit),
		done:     make(chan struct{}),
	}
}

func (l *limitedTCPListener) Accept() (net.Conn, error) {
	select {
	case <-l.done:
		return nil, net.ErrClosed

	case l.slots <- struct{}{}:
	}

	// A slot and listener closure may become ready together.
	select {
	case <-l.done:
		<-l.slots
		return nil, net.ErrClosed

	default:
	}

	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}

	// Do not hand a newly accepted connection to the service
	// when listener closure has already been observed.
	select {
	case <-l.done:
		_ = conn.Close()
		<-l.slots
		return nil, net.ErrClosed

	default:
	}

	return &limitedTCPConnection{
		Conn: conn,
		release: func() {
			<-l.slots
		},
	}, nil
}

func (l *limitedTCPListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.done)
		l.closeErr = l.Listener.Close()
	})

	return l.closeErr
}

// limitedTCPConnection releases its admission slot exactly once,
// even when service cleanup closes the connection concurrently.
type limitedTCPConnection struct {
	net.Conn

	release   func()
	closeOnce sync.Once
	closeErr  error
}

func (c *limitedTCPConnection) Close() error {
	c.closeOnce.Do(func() {
		defer c.release()

		c.closeErr = c.Conn.Close()
	})

	return c.closeErr
}
