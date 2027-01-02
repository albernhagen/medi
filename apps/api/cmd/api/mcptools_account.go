package main

import (
	"context"
	"errors"

	"medi/internal/auth"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// whoAmIResult is the answer of the whoami tool.
type whoAmIResult struct {
	Email string `json:"email" jsonschema:"the email of the Medi account this connection uses"`
	Owner bool   `json:"owner" jsonschema:"whether that account manages Medi's invite list"`
}

func init() {
	addMCPTools(func(app *App, server *mcp.Server) {
		mcp.AddTool(server, &mcp.Tool{
			Name:        "whoami",
			Title:       "Who is signed in",
			Description: "Returns the email of the Medi account this connection is signed in to, and whether it is Medi's owner. Use it when the person asks which account is connected.",
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(bool)},
		}, app.mcpWhoAmI)
	})
}

func (app *App) mcpWhoAmI(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, whoAmIResult, error) {
	user, err := mcpUser(ctx)
	if err != nil {
		return nil, whoAmIResult{}, err
	}
	return nil, whoAmIResult{Email: user.Email, Owner: app.isOwner(user)}, nil
}

// mcpUser is the signed-in, invited user of a tool call.
func mcpUser(ctx context.Context) (auth.User, error) {
	user, ok := auth.UserFrom(ctx)
	if !ok {
		// Only reachable if /mcp is registered without requireMCPToken.
		return auth.User{}, errors.New("not signed in")
	}
	return user, nil
}
