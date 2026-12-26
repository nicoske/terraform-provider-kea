package keadhcp4_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/wfdewith/terraform-provider-kea/kea"
	"github.com/wfdewith/terraform-provider-kea/kea/keadhcp4"
)

// blockingServer holds subnet4-get until released.
type blockingServer struct {
	mu       sync.Mutex
	commands []string
	reached  chan struct{}
	release  chan struct{}
}

func (s *blockingServer) Send(_ context.Context, req kea.CommandRequest, resp *kea.CommandResponse) error {
	s.mu.Lock()
	s.commands = append(s.commands, req.Command)
	s.mu.Unlock()

	if req.Command == "subnet4-get" {
		resp.Arguments = json.RawMessage(`{"subnet4": [{"id": 1, "subnet": "192.0.2.0/24"}]}`)
		close(s.reached)
		<-s.release
	}
	return nil
}

func TestClient_changesDoNotOverlap(t *testing.T) {
	server := &blockingServer{reached: make(chan struct{}), release: make(chan struct{})}
	client := keadhcp4.NewClient(server)

	var wg sync.WaitGroup
	wg.Go(func() {
		err := client.UpdateSubnet(t.Context(), keadhcp4.Subnet{ID: 1, Subnet: netip.MustParsePrefix("192.0.2.0/24")})
		if err != nil {
			t.Error(err)
		}
	})
	<-server.reached

	wg.Go(func() {
		if err := deleteReservation(client); err != nil {
			t.Error(err)
		}
	})
	time.Sleep(100 * time.Millisecond)
	close(server.release)
	wg.Wait()

	update, del := -1, -1
	for i, command := range server.commands {
		switch command {
		case "subnet4-update":
			update = i
		case "reservation-del":
			del = i
		}
	}
	if update < 0 || del < update {
		t.Errorf("reservation changed during the subnet update: %v", server.commands)
	}
}
