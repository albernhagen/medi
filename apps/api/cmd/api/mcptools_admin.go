package main

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Claude's get_admin_status (MEDI-835), for Medi's owner only: the Admin page's jobs and caps. It has no email, no
// invite list and nobody's last-used day, and no other tool has anyone else's.
func init() {
	addOwnerMCPTools(func(app *App, server *mcp.Server) {
		mcp.AddTool(server, &mcp.Tool{
			Name:  "get_admin_status",
			Title: "Medi's jobs and daily caps",
			Description: "For Medi's owner: when each daily job last finished and whether it worked, and how much of each daily cap is used today. " +
				"Use it when they ask whether Medi itself is working. A job with late true hasn't finished for over 26 hours. used is left out when the count can't be read.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)},
		}, app.mcpGetAdminStatus)
	})
}

func (app *App) mcpGetAdminStatus(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, AdminStatusResponse, error) {
	// Nobody else's server has this tool. This holds if that ever breaks.
	if user, err := mcpUser(ctx); err != nil || !app.isOwner(user) {
		return nil, AdminStatusResponse{}, errors.New("only Medi's owner can do this")
	}
	return nil, newAdminStatusResponse(app.adminStatus.Read(ctx)), nil
}
