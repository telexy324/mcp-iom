package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"os"
	"time"
)

type authenticated struct{ token string }

func (a authenticated) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	endpoint := flag.String("endpoint", "http://127.0.0.1:8080/mcp", "MCP endpoint")
	tool := flag.String("tool", "", "tool name; empty lists tools")
	args := flag.String("args", "{}", "JSON arguments")
	flag.Parse()
	var input map[string]any
	if e := json.Unmarshal([]byte(*args), &input); e != nil {
		return fmt.Errorf("invalid JSON arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "ops-debug", Version: "1"}, nil)
	session, e := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: *endpoint, HTTPClient: &http.Client{Transport: authenticated{os.Getenv("MCP_AUTH_TOKEN")}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, MaxRetries: -1}, nil)
	if e != nil {
		return fmt.Errorf("MCP connection failed (check endpoint, connectivity and token)")
	}
	defer session.Close()
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if *tool == "" {
		out, e := session.ListTools(ctx, nil)
		if e != nil {
			return fmt.Errorf("tools/list failed")
		}
		return enc.Encode(out)
	}
	out, e := session.CallTool(ctx, &mcp.CallToolParams{Name: *tool, Arguments: input})
	if e != nil {
		return fmt.Errorf("tools/call failed")
	}
	if e = enc.Encode(out); e != nil {
		return e
	}
	if out.IsError {
		return fmt.Errorf("tool returned an error")
	}
	return nil
}
