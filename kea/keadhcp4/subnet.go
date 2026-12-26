package keadhcp4

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"

	"github.com/wfdewith/terraform-provider-kea/kea"
	"github.com/wfdewith/terraform-provider-kea/kea/keaquery"
)

func (c *Client) GetSubnets(ctx context.Context, target kea.OperationTarget) ([]Subnet, error) {
	result, err := kea.ExecWithResponse[struct {
		Subnets []Subnet `json:"subnets"`
	}](ctx, c.transport, "subnet4-list", kea.WithTarget(target, struct{}{}))

	if err != nil {
		return nil, err
	}

	if result == nil {
		return []Subnet{}, nil
	}

	return result.Subnets, nil
}

func (c *Client) GetSubnet(ctx context.Context, query keaquery.SubnetQuery) (*Subnet, error) {
	result, err := kea.ExecWithResponse[struct {
		Subnet4 []Subnet `json:"subnet4"`
	}](ctx, c.transport, "subnet4-get", query)

	if err != nil {
		return nil, err
	}

	if result == nil || len(result.Subnet4) == 0 {
		return nil, nil
	}

	subnet := &result.Subnet4[0]
	subnet.SharedNetworkName, err = c.sharedNetworkName(ctx, subnet.ID)
	if err != nil {
		return nil, fmt.Errorf("reading shared network of subnet %d: %w", subnet.ID, err)
	}
	return subnet, nil
}

// subnet4-get does not report it
func (c *Client) sharedNetworkName(ctx context.Context, id uint32) (*string, error) {
	result, err := kea.ExecWithResponse[struct {
		Subnets []struct {
			ID                uint32  `json:"id"`
			SharedNetworkName *string `json:"shared-network-name"`
		} `json:"subnets"`
	}](ctx, c.transport, "subnet4-list", struct{}{})
	if err != nil || result == nil {
		return nil, err
	}

	for _, subnet := range result.Subnets {
		if subnet.ID == id {
			return subnet.SharedNetworkName, nil
		}
	}
	return nil, nil
}

func (c *Client) AddSubnet(ctx context.Context, subnet Subnet) error {
	return c.exec(ctx, "subnet added", "subnet4-add", struct {
		Subnet4 []Subnet `json:"subnet4"`
	}{[]Subnet{subnet}})
}

// UpdateSubnet keeps the settings Subnet does not model.
func (c *Client) UpdateSubnet(ctx context.Context, subnet Subnet) error {
	c.changes.Lock()
	defer c.changes.Unlock()

	current, err := kea.ExecWithResponse[struct {
		Subnet4 []json.RawMessage `json:"subnet4"`
	}](ctx, c.transport, "subnet4-get", keaquery.SubnetByID(subnet.ID))
	if err != nil {
		return fmt.Errorf("reading current subnet: %w", err)
	}
	if current == nil || len(current.Subnet4) == 0 {
		return fmt.Errorf("subnet %d not found", subnet.ID)
	}

	var old struct {
		Subnet netip.Prefix `json:"subnet"`
	}
	if err := json.Unmarshal(current.Subnet4[0], &old); err != nil {
		return fmt.Errorf("reading current subnet: %w", err)
	}
	if old.Subnet != subnet.Subnet {
		if err := c.checkReservations(ctx, subnet.ID, subnet.Subnet); err != nil {
			return err
		}
	}

	merged, err := mergeSubnet(current.Subnet4[0], subnet)
	if err != nil {
		return fmt.Errorf("merging current subnet: %w", err)
	}

	return c.execLocked(ctx, "subnet updated", "subnet4-update", struct {
		Subnet4 []json.RawMessage `json:"subnet4"`
	}{[]json.RawMessage{merged}})
}

func (c *Client) DeleteSubnet(ctx context.Context, id uint32) error {
	return c.exec(ctx, "subnet deleted", "subnet4-del", struct {
		ID uint32 `json:"id"`
	}{id})
}
