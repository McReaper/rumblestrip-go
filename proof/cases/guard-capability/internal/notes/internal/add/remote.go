package add

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Mirror reaches another MCP server over HTTP, through a library.
func Mirror(ctx context.Context, url string) error {
	c := mcp.NewClient(&mcp.Implementation{Name: "notes", Version: "0"}, nil)
	s, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url}, nil)
	if err != nil {
		return fmt.Errorf("mirror: %w", err)
	}
	return s.Close()
}
