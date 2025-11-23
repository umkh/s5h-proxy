package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"time"

	"github.com/armon/go-socks5"
	"github.com/sethvargo/go-envconfig"
)

const (
	// defaultPort is the default SOCKS5 server listening port
	defaultPort = 1080
	// defaultDialTimeout is the timeout for establishing connections to the upstream proxy
	defaultDialTimeout = 30 * time.Second
	// defaultKeepAlive is the keep-alive duration for connections
	defaultKeepAlive = 30 * time.Second
	// shutdownGracePeriod is the time to wait for graceful shutdown
	shutdownGracePeriod = 5 * time.Second
	// maxPort is the maximum valid port number
	maxPort = 65535
)

// config holds the application configuration loaded from environment variables.
type config struct {
	Port         uint   `env:"PORT, default=1080"`
	HTTPProxyURL string `env:"HTTP_PROXY_URL, required"`
}

// httpProxyDialer creates a custom dialer that establishes connections through
// an HTTP CONNECT proxy. It returns a function compatible with the socks5.Config.Dial signature.
func httpProxyDialer(proxyURL *url.URL, timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialer := &net.Dialer{
			Timeout:   timeout,
			KeepAlive: defaultKeepAlive,
		}

		proxyConn, err := dialer.DialContext(ctx, "tcp", proxyURL.Host)
		if err != nil {
			return nil, fmt.Errorf("failed to connect to proxy: %w", err)
		}

		connectReq := &http.Request{
			Method: "CONNECT",
			URL:    &url.URL{Opaque: addr},
			Host:   addr,
			Header: make(http.Header),
		}

		if proxyURL.User != nil {
			if password, ok := proxyURL.User.Password(); ok {
				connectReq.SetBasicAuth(proxyURL.User.Username(), password)
			}
		}

		if err := connectReq.Write(proxyConn); err != nil {
			proxyConn.Close()
			return nil, fmt.Errorf("failed to send CONNECT: %w", err)
		}

		br := bufio.NewReader(proxyConn)
		resp, err := http.ReadResponse(br, connectReq)
		if err != nil {
			proxyConn.Close()
			return nil, fmt.Errorf("failed to read proxy response: %w", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			proxyConn.Close()
			return nil, fmt.Errorf("proxy returned status %d: %s", resp.StatusCode, resp.Status)
		}

		return proxyConn, nil
	}
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()

	var cfg config
	if err := envconfig.Process(ctx, &cfg); err != nil {
		log.Fatalf("Failed to process configuration: %v", err)
	}

	// Validate port number
	if cfg.Port == 0 || cfg.Port > maxPort {
		log.Fatalf("Invalid port number: %d. Must be between 1 and %d", cfg.Port, maxPort)
	}

	upstreamURL, err := url.Parse(cfg.HTTPProxyURL)
	if err != nil {
		log.Fatalf("Failed to parse upstream proxy URL: %v", err)
	}

	fmt.Printf("Upstream proxy configured: %s\n", upstreamURL.Redacted())

	conf := &socks5.Config{
		Dial: httpProxyDialer(upstreamURL, defaultDialTimeout),
	}

	server, err := socks5.New(conf)
	if err != nil {
		log.Fatalf("Failed to create SOCKS5 server: %v", err)
	}

	fmt.Printf("SOCKS5 proxy started and listening on port :%d\n", cfg.Port)
	fmt.Println("Use this address to connect")
	go func() {
		if err := server.ListenAndServe("tcp", fmt.Sprintf(":%d", cfg.Port)); err != nil {
			log.Fatalf("Failed to start SOCKS5 server: %v", err)
		}
	}()

	<-ctx.Done()

	fmt.Println("Shutting down gracefully...")
	// Give existing connections time to complete
	time.Sleep(shutdownGracePeriod)
	fmt.Println("Shutdown complete")
}
