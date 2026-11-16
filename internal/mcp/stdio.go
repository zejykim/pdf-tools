package mcpserver

import (
	"github.com/mark3labs/mcp-go/server"
)

// ServeStdio runs the MCP server over standard input/output.
func ServeStdio() error {
	s := NewServer()
	return server.ServeStdio(s)
}

