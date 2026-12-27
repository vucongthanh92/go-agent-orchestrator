package orchestration

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineConfigurationCannotLoadLiveCredentialsOrOpenCode(t *testing.T) {
	for _, runtime := range []string{"opencode", "claude"} {
		t.Run(runtime, func(t *testing.T) {
			config := AssignedConfig{OfflineFixtureBinary: "/not-launched", Runtimes: map[string]NativeConfig{runtime: {Version: "fixture-only", ClaudeKeychain: runtime == "claude"}}}
			_, _, err := BuildAssigned(config, filepath.Join(t.TempDir(), "state"), "/not-executed", "sha256:"+strings.Repeat("a", 64))
			if err == nil || !strings.Contains(err.Error(), "offline") {
				t.Fatal("offline configuration accepted native account runtime", err)
			}
		})
	}
}
