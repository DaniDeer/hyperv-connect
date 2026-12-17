package gateway

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// startWorker registers a service worker before starting it.
func (r *Runtime) startWorker(fn func()) {
	r.workers.Add(1)

	go func() {
		defer r.workers.Done()
		fn()
	}()
}

func (r *Runtime) startServices() error {
	httpListener, err := gonet.ListenTCP(
		r.stack, virtualAddress(8080), ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		log.Printf("HTTP request from %q", req.RemoteAddr) // #nosec G706 -- Quoted string escapes log control characters.
		w.Header().Set("Content-Type", "text/plain")
		if _, err := fmt.Fprintln(w, "PASS: native TCP networking"); err != nil {
			log.Printf("HTTP response failed: %v", err)
		}
	})

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		BaseContext: func(net.Listener) context.Context {
			return r.lifecycle.Context()
		},
	}

	r.closers = append(r.closers, func(ctx context.Context) {
		if err := httpServer.Shutdown(ctx); err != nil {
			_ = httpServer.Close()
		}

		_ = httpListener.Close()
	})

	r.startWorker(func() {
		log.Printf("HTTP service: %s:8080", gatewayIP)
		log.Printf(
			"HTTP service ended: %v",
			httpServer.Serve(httpListener),
		)
	})

	udpAddress := virtualAddress(9000)

	udpConn, err := gonet.DialUDP(
		r.stack, &udpAddress, nil, ipv4.ProtocolNumber,
	)
	if err != nil {
		return err
	}

	r.closers = append(r.closers, func(context.Context) {
		_ = udpConn.Close()
	})

	r.startWorker(func() {
		log.Printf("UDP service: %s:9000", gatewayIP)

		buffer := make([]byte, 2048)

		for {
			n, remote, err := udpConn.ReadFrom(buffer)
			if err != nil {
				log.Printf("UDP service ended: %v", err)
				return
			}

			log.Printf("UDP request from %s", remote)

			if _, err := udpConn.WriteTo(
				buffer[:n],
				remote,
			); err != nil {
				log.Printf("UDP response failed: %v", err)
			}
		}
	})

	if err := r.startDNS(); err != nil {
		return err
	}

	return r.startDHCP()
}
