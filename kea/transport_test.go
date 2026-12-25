package kea_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wfdewith/terraform-provider-kea/kea"
)

func TestTransport_timeout(t *testing.T) {
	const timeout = 50 * time.Millisecond

	tests := map[string]func(t *testing.T) kea.Transport{
		"http": func(t *testing.T) kea.Transport {
			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
			t.Cleanup(server.Close)
			t.Cleanup(func() { close(release) })
			return &kea.HTTPTransport{Endpoint: server.URL, Timeout: timeout}
		},
		"unix": func(t *testing.T) kea.Transport {
			// t.TempDir can be too long
			dir, err := os.MkdirTemp("", "kea")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			socket := filepath.Join(dir, "kea.sock")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = listener.Close() })
			return &kea.UnixTransport{SocketPath: socket, Timeout: timeout}
		},
	}

	for name, newTransport := range tests {
		t.Run(name, func(t *testing.T) {
			transport := newTransport(t)
			result := make(chan error, 1)
			go func() { result <- kea.Exec(context.Background(), transport, "config-write", struct{}{}) }()

			select {
			case err := <-result:
				if err == nil {
					t.Fatal("expected an error from a server that does not answer")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("command did not time out")
			}
		})
	}
}
