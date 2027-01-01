package weather

import "medi/internal/providers/openmeteo"

// MCPCapShare is the part of the API's daily Open-Meteo cap that every tool Claude calls may spend, all of them
// together (ADR-0365). The site's pages can use the rest whatever Claude asks.
const MCPCapShare = 0.25

// MCPShare is that share of budget, the API's. A tool that can call Open-Meteo spends from the one the API
// builds, never from budget and never from a second share. total keeps the day's count in Firestore, so an API
// restart or a second instance doesn't start it again at zero.
func MCPShare(budget *openmeteo.DailyBudget, total openmeteo.SharedTotal) *openmeteo.DailyBudget {
	return budget.Share(budget.Limit()*MCPCapShare, "mcp").WithSharedTotal(total)
}
