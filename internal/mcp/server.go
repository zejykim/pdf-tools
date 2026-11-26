package mcpserver

import (
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewServer creates an MCP server instance with all 8 PdfTools tools registered.
func NewServer(version string) *mcp.Server {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}

	srv := mcp.NewServer(&mcp.Implementation{
		Name:    "pdftools",
		Version: v,
	}, nil)

	registerTools(srv)
	return srv
}
