// ops-query is an operator-only metadata query client. It does not expose an HTTP proxy.
package main

import (
	"bank-ops-mcp/internal/config"
	"bank-ops-mcp/internal/provider"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	kind := flag.String("query", "", "cmdb_relation_types, cmdb_attributes, or itsm_fields")
	filter := flag.String("filter", "", "CMDB class code or ITSM field keyword")
	flag.Parse()
	c, e := config.Load()
	if e != nil {
		return e
	}
	var level slog.Level
	_ = level.UnmarshalText([]byte(c.LogLevel))
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})))
	if c.Mode != "http" {
		return fmt.Errorf("DATA_MODE=http required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.Timeout)*time.Second)
	defer cancel()
	out, e := provider.NewHTTP(c).QueryMetadata(ctx, *kind, *filter)
	if e != nil {
		return e
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
