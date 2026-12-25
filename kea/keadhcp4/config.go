package keadhcp4

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/wfdewith/terraform-provider-kea/kea"
)

// ConfigWrite writes the running configuration to filename, or to the file
// Kea was started with when filename is empty. Kea only accepts files in the
// directory of its startup configuration file.
func (c *Client) ConfigWrite(ctx context.Context, filename string) error {
	return kea.Exec(ctx, c.transport, "config-write", struct {
		Filename string `json:"filename,omitempty"`
	}{filename})
}

// ConfigHash returns the SHA-256 hash of the running configuration.
func (c *Client) ConfigHash(ctx context.Context) (string, error) {
	result, err := kea.ExecWithResponse[struct {
		Hash string `json:"hash"`
	}](ctx, c.transport, "config-hash-get", struct{}{})

	if err != nil {
		return "", err
	}

	if result == nil {
		return "", nil
	}

	return result.Hash, nil
}

func (c *Client) hasHostsDatabase(ctx context.Context) (bool, error) {
	result, err := kea.ExecWithResponse[struct {
		Dhcp4 struct {
			HostsDatabase  map[string]any   `json:"hosts-database"`
			HostsDatabases []map[string]any `json:"hosts-databases"`
		} `json:"Dhcp4"`
	}](ctx, c.transport, "config-get", struct{}{})

	if err != nil {
		return false, err
	}

	if result == nil {
		return false, nil
	}

	return len(result.Dhcp4.HostsDatabase) > 0 || len(result.Dhcp4.HostsDatabases) > 0, nil
}

type configSubnet struct {
	ID           uint32 `json:"id"`
	Reservations []struct {
		IPAddress *netip.Addr `json:"ip-address"`
	} `json:"reservations"`
}

// Kea does not load a configuration with a reservation outside its subnet.
func (c *Client) checkReservations(ctx context.Context, id uint32, prefix netip.Prefix) error {
	result, err := kea.ExecWithResponse[struct {
		Dhcp4 struct {
			Subnet4        []configSubnet `json:"subnet4"`
			SharedNetworks []struct {
				Subnet4 []configSubnet `json:"subnet4"`
			} `json:"shared-networks"`
		} `json:"Dhcp4"`
	}](ctx, c.transport, "config-get", struct{}{})
	if err != nil {
		return fmt.Errorf("reading reservations: %w", err)
	}
	if result == nil {
		return nil
	}

	subnets := result.Dhcp4.Subnet4
	for _, network := range result.Dhcp4.SharedNetworks {
		subnets = append(subnets, network.Subnet4...)
	}

	var outside []string
	for _, subnet := range subnets {
		if subnet.ID != id {
			continue
		}
		for _, reservation := range subnet.Reservations {
			if ip := reservation.IPAddress; ip != nil && !ip.IsUnspecified() && !prefix.Contains(*ip) {
				outside = append(outside, ip.String())
			}
		}
	}
	if len(outside) > 0 {
		return fmt.Errorf("reservations outside %s, delete them first: %s", prefix, strings.Join(outside, ", "))
	}
	return nil
}
