package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// ComputeShell runs shell commands on one of the account's computers.
type ComputeShell struct {
	c    *Client
	path string
	at   string
}

type execBody struct {
	Method    string         `json:"method"`
	Path      string         `json:"path"`
	Body      map[string]any `json:"body,omitempty"`
	TimeoutMs int            `json:"timeout_ms"`
}

const sandboxes = "/api/cerver/provider/sandboxes"

func (c *Client) ComputeShell(ctx context.Context, computeID string) (*ComputeShell, error) {
	b := &ComputeShell{c: c, path: "/v2/computes/" + computeID + "/exec"}
	var out struct {
		ID string `json:"sandbox_id"`
	}
	if err := b.do(ctx, execBody{"POST", sandboxes, map[string]any{"engine": "shell", "timeout_ms": 1800_000}, 20_000}, &out); err != nil {
		return nil, err
	}
	if out.ID == "" {
		return nil, fmt.Errorf("that computer opened no shell")
	}
	b.at = sandboxes + "/" + out.ID
	return b, nil
}

func (b *ComputeShell) do(ctx context.Context, req execBody, out any) error {
	var resp struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	if err := b.c.Do(ctx, "POST", b.path, req, &resp); err != nil {
		return err
	}
	if resp.Status >= 300 {
		return fmt.Errorf("that computer answered %d: %.300s", resp.Status, resp.Body)
	}
	return json.Unmarshal(resp.Body, out)
}

// Run returns what the command printed; a command that fails is an error.
func (b *ComputeShell) Run(ctx context.Context, script string) (string, error) {
	var out struct {
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		ExitCode *int   `json:"exit_code"`
	}
	if err := b.do(ctx, execBody{"POST", b.at + "/run", map[string]any{"code": script, "timeout": 60}, 70_000}, &out); err != nil {
		return "", err
	}
	if out.ExitCode == nil || *out.ExitCode != 0 {
		code := "no exit code"
		if out.ExitCode != nil {
			code = fmt.Sprintf("exit %d", *out.ExitCode)
		}
		return out.Stdout, fmt.Errorf("%s: %.300s", code, strings.TrimSpace(out.Stderr))
	}
	return out.Stdout, nil
}

// StopCompute turns a rented computer off.
func (c *Client) StopCompute(ctx context.Context, computeID string) error {
	return c.Do(ctx, "POST", "/v2/computes/"+computeID+"/stop", map[string]any{}, nil)
}
