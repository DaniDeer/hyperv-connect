package echo

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

type statsTestConnection struct {
	input       *bytes.Reader
	output      bytes.Buffer
	writeLimit  int
	writeErr    error
	writeClosed bool
}

// Verify interface compatibility at compile time.
var _ Connection = (*statsTestConnection)(nil)

func (c *statsTestConnection) LocalAddr() net.Addr {
	return &net.TCPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: 8080,
	}
}

func (c *statsTestConnection) RemoteAddr() net.Addr {
	return &net.TCPAddr{
		IP:   net.IPv4(127, 0, 0, 1),
		Port: 12345,
	}
}

func (c *statsTestConnection) Read(p []byte) (int, error) {
	return c.input.Read(p)
}

func (c *statsTestConnection) Write(p []byte) (int, error) {
	if c.writeErr != nil && len(p) > c.writeLimit {
		n, _ := c.output.Write(p[:c.writeLimit])
		return n, c.writeErr
	}

	return c.output.Write(p)
}

func (c *statsTestConnection) CloseWrite() error {
	c.writeClosed = true
	return nil
}

func (c *statsTestConnection) Close() error {
	return nil
}

func (c *statsTestConnection) SetDeadline(time.Time) error {
	return nil
}

func (c *statsTestConnection) SetReadDeadline(time.Time) error {
	return nil
}

func (c *statsTestConnection) SetWriteDeadline(time.Time) error {
	return nil
}

func TestServeWithStatsCompleteEcho(t *testing.T) {
	payload := []byte("controlled echo payload")

	conn := &statsTestConnection{
		input: bytes.NewReader(payload),
	}

	result, err := ServeWithStats(
		context.Background(),
		conn,
		1024,
	)
	if err != nil {
		t.Fatal(err)
	}

	want := Result{
		ReadBytes:    int64(len(payload)),
		WrittenBytes: int64(len(payload)),
	}

	if result != want {
		t.Fatalf("expected %+v, got %+v", want, result)
	}

	if !bytes.Equal(conn.output.Bytes(), payload) {
		t.Fatal("echo payload mismatch")
	}

	if !conn.writeClosed {
		t.Fatal("echo write side was not closed")
	}
}

func TestServeWithStatsPartialWrite(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 1024)
	writeErr := errors.New("injected partial write failure")

	conn := &statsTestConnection{
		input:      bytes.NewReader(payload),
		writeLimit: 768,
		writeErr:   writeErr,
	}

	result, err := ServeWithStats(
		context.Background(),
		conn,
		2048,
	)

	if !errors.Is(err, writeErr) {
		t.Fatalf("unexpected write error: %v", err)
	}

	want := Result{
		ReadBytes:    1024,
		WrittenBytes: 768,
	}

	if result != want {
		t.Fatalf("expected %+v, got %+v", want, result)
	}

	if conn.output.Len() != 768 {
		t.Fatal("incorrect written payload size")
	}

	if conn.writeClosed {
		t.Fatal("unexpected half-close after write failure")
	}
}

func TestServeWithStatsBoundedDrain(t *testing.T) {
	payload := []byte("abcdefghijkl")

	conn := &statsTestConnection{
		input: bytes.NewReader(payload),
	}

	result, err := ServeWithStats(
		context.Background(),
		conn,
		4,
	)
	if err != nil {
		t.Fatal(err)
	}

	want := Result{
		ReadBytes:      4,
		WrittenBytes:   4,
		DiscardedBytes: 4,
	}

	if result != want {
		t.Fatalf("expected %+v, got %+v", want, result)
	}

	if conn.output.String() != "abcd" {
		t.Fatal("excess payload was echoed")
	}

	if conn.input.Len() != 4 {
		t.Fatal("shutdown drain exceeded configured limit")
	}

	if !conn.writeClosed {
		t.Fatal("missing write-side shutdown")
	}
}

func TestServeWithStatsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(
		context.Background(),
	)
	cancel()

	conn := &statsTestConnection{
		input: bytes.NewReader([]byte("payload")),
	}

	result, err := ServeWithStats(ctx, conn, 1024)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected cancellation result: %v", err)
	}

	if result != (Result{}) {
		t.Fatalf("unexpected transfer statistics: %+v", result)
	}

	if conn.output.Len() != 0 {
		t.Fatal("payload written after cancellation")
	}

	if conn.input.Len() != len("payload") {
		t.Fatal("payload consumed after cancellation")
	}
}

func TestServeLegacyStatisticsCompatibility(t *testing.T) {
	writeErr := errors.New("injected write failure")

	conn := &statsTestConnection{
		input:      bytes.NewReader([]byte("abcdefgh")),
		writeLimit: 3,
		writeErr:   writeErr,
	}

	n, err := Serve(
		context.Background(),
		conn,
		1024,
	)

	if !errors.Is(err, writeErr) {
		t.Fatalf("unexpected legacy error: %v", err)
	}

	if n != 3 {
		t.Fatalf("expected 3 written bytes, got %d", n)
	}
}
