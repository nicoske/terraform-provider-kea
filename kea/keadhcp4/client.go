package keadhcp4

import (
	"context"
	"fmt"
	"sync"

	"github.com/hashicorp/go-version"
	"github.com/wfdewith/terraform-provider-kea/kea"
)

type Client struct {
	transport           kea.Transport
	configWriteFilename string

	changes sync.Mutex // one change at a time

	mu      sync.Mutex
	version *version.Version
	target  kea.OperationTarget
}

// ClientOption configures optional behaviour of a Client.
type ClientOption func(*Client)

// WithConfigWriteFilename makes config-write write to filename instead of the
// file Kea was started with.
func WithConfigWriteFilename(filename string) ClientOption {
	return func(c *Client) {
		c.configWriteFilename = filename
	}
}

func NewClient(transport kea.Transport, opts ...ClientOption) *Client {
	c := &Client{transport: transport}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *Client) Version(ctx context.Context) (*version.Version, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.version != nil {
		return c.version, nil
	}

	v, err := kea.GetVersion(ctx, c.transport)
	if err != nil {
		return nil, err
	}

	c.version = v
	return v, nil
}

// ConfigWriteError reports a command that Kea applied to its running
// configuration but could not write to disk.
type ConfigWriteError struct {
	Done string
	Err  error
}

func (e *ConfigWriteError) Error() string {
	return fmt.Sprintf("%s but config-write failed: %v", e.Done, e.Err)
}

func (e *ConfigWriteError) Unwrap() error {
	return e.Err
}

func (c *Client) exec(ctx context.Context, done, command string, arguments any) error {
	c.changes.Lock()
	defer c.changes.Unlock()
	return c.execLocked(ctx, done, command, arguments)
}

// execLocked runs command between two config-write, with changes locked.
func (c *Client) execLocked(ctx context.Context, done, command string, arguments any) error {
	if err := c.ConfigWrite(ctx, c.configWriteFilename); err != nil {
		return fmt.Errorf("config-write failed, so nothing was changed: %w", err)
	}
	if err := kea.Exec(ctx, c.transport, command, arguments); err != nil {
		return err
	}
	if err := c.ConfigWrite(ctx, c.configWriteFilename); err != nil {
		return &ConfigWriteError{Done: done, Err: err}
	}
	return nil
}

// ReservationTarget returns the operation target for reservation commands:
// the hosts database when the server has one, otherwise its running
// configuration, which config-write saves to disk.
func (c *Client) ReservationTarget(ctx context.Context) (kea.OperationTarget, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.target != "" {
		return c.target, nil
	}

	hasDatabase, err := c.hasHostsDatabase(ctx)
	if err != nil {
		return "", fmt.Errorf("detecting hosts database: %w", err)
	}

	c.target = kea.OperationTargetMemory
	if hasDatabase {
		c.target = kea.OperationTargetDatabase
	}
	return c.target, nil
}
