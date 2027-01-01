package main

import "github.com/modelcontextprotocol/go-sdk/mcp"

// mcpToolGroups holds every group of tools Claude can use. A group is one file, mcptools_<group>.go, that adds
// itself in its own init with addMCPTools, so two tickets that add tools never edit the same line.
var mcpToolGroups []func(app *App, server *mcp.Server)

// mcpOwnerToolGroups holds the groups only Medi's owner gets. They are on a server of their own, so for anyone
// else these tools are not in the list and a call finds no such tool (MEDI-835, ADR-0376).
var mcpOwnerToolGroups []func(app *App, server *mcp.Server)

// addOwnerMCPTools registers a group for the owner only. Its tools still check isOwner themselves.
func addOwnerMCPTools(add func(app *App, server *mcp.Server)) {
	mcpOwnerToolGroups = append(mcpOwnerToolGroups, add)
}

// addMCPTools registers a group. add gives the server its tools with mcp.AddTool; app has the services they
// read. In a tool, auth.UserFrom(ctx) is the signed-in, invited user, as in any other handler.
func addMCPTools(add func(app *App, server *mcp.Server)) {
	mcpToolGroups = append(mcpToolGroups, add)
}
