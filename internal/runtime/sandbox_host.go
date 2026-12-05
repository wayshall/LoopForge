package runtime

import (
	"fmt"
	"os"
	"strings"

	"agentflow/internal/domain"
)

// OpenHostSandbox is an explicit Runner-local choice. Catalog profiles cannot
// select this driver, and platform execution never calls this constructor.
func OpenHostSandbox(id, workspace string, profile domain.SandboxProfile) (Sandbox, error) {
	switch strings.TrimSpace(profile.Driver) {
	case domain.SandboxDriverNative, domain.SandboxDriverSeatbelt, domain.SandboxDriverBwrap:
	default:
		return nil, fmt.Errorf("宿主机模式仅适用于 Native 环境")
	}
	if strings.TrimSpace(workspace) == "" {
		return nil, fmt.Errorf("runner workspace is required")
	}
	if err := os.MkdirAll(workspace, 0700); err != nil {
		return nil, err
	}
	return &localSandbox{id: id, workspace: workspace, driver: "host", environment: profile.Environment}, nil
}

// Keep generated CLI settings, login leases and cleanup paths private, while
// desktop tools spawned by the CLI see the Runner user's real home. Providers
// whose hooks/config depend on HOME cannot safely use this mode yet.
func hostCommandEnvironment(command CommandSpec, env []string) ([]string, error) {
	if IsAgentCLI(command.Provider) || command.Provider == "codebuddy" {
		return nil, fmt.Errorf("宿主机模式暂不支持 CLI %s，请使用 Codex、Claude Code 或将 Runner native-mode 改回 sandbox", command.Provider)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil, fmt.Errorf("宿主机模式无法确定 Runner 用户的 HOME")
	}
	for _, key := range []string{"CODEX_HOME", "CLAUDE_CONFIG_DIR"} {
		provider := "codex"
		if key == "CLAUDE_CONFIG_DIR" {
			provider = "claude-code"
		}
		if command.Provider == provider && lookupEnvSlice(env, key) == "" {
			return nil, fmt.Errorf("宿主机模式要求 %s 使用独立的 %s", provider, key)
		}
	}
	env = upsertEnv(env, "HOME", home)
	env = upsertEnv(env, "AGENTFLOW_NATIVE_MODE", "host")
	return env, nil
}
