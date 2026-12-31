package main

import "github.com/modelcontextprotocol/go-sdk/mcp"

// mcpToolGroups holds every group of tools Claude can use. A group is one file, mcptools_<group>.go, that adds
// itself in its own init with addMCPTools, so two tickets that add tools never edit the same line.
var mcpToolGroups []func(app *App, server *mcp.Server)

// addMCPTools registers a group. add gives the server its tools with mcp.AddTool; app has the services they
// read. In a tool, auth.UserFrom(ctx) is the signed-in, invited user, as in any other handler.
func addMCPTools(add func(app *App, server *mcp.Server)) {
	mcpToolGroups = append(mcpToolGroups, add)
}
