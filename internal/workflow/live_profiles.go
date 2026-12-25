package workflow

import "github.com/vucongthanh92/go-agent-orchestrator/internal/agent"

func LiveProfiles() (agent.Profile, agent.Profile) {
	return agent.Profile{ID: "codex-primary", Mode: "primary", Priority: 100, Model: agent.Model{ProviderID: "openai", ID: "gpt-5.6-luna", Variant: "low"}}, agent.Profile{ID: "gemini-assistant", Mode: "subagent", Priority: 50, Model: agent.Model{ProviderID: "google", ID: "gemini-3.6-flash", Variant: "minimal"}}
}
func LiveConfiguration(image string) string {
	a, b := LiveProfiles()
	return LiveConfigurationFor(image, a, b)
}
func LiveConfigurationFor(image string, a, b agent.Profile) string {
	return digest(string(mustJSON([]any{LiveProtocolVersion, image, "opencode2.5.1", "go1.27.5", a, b, fixtureCommands(), fixtureFiles("")})))
}
