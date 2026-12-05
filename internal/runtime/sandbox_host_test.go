package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
)

func TestHostCommandKeepsDesktopHomeAndPrivateCLIConfig(t *testing.T) {
	hostHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	privateHome := t.TempDir()
	s := &localSandbox{id: "host-test", workspace: t.TempDir(), driver: "host"}
	command := WithCommandEnvironment(CommandSpec{Provider: "codex", Argv: []string{"/bin/sh", "-c", `printf '%s\n' "$HOME" "$CODEX_HOME" "$PWD"`}}, map[string]string{
		"HOME": privateHome, "CODEX_HOME": filepath.Join(privateHome, ".codex"),
	})
	cmd, err := s.command(t.Context(), command, controlledBaseEnvironment(os.Environ()))
	if err != nil {
		t.Fatal(err)
	}
	if got := lookupEnvSlice(cmd.Env, "HOME"); got != hostHome {
		t.Fatalf("desktop tools receive HOME=%q, want host HOME %q", got, hostHome)
	}
	if got := lookupEnvSlice(cmd.Env, "CODEX_HOME"); got != filepath.Join(privateHome, ".codex") {
		t.Fatalf("CLI config left the conversation directory: %q", got)
	}
	if got := command.environment["HOME"]; got != privateHome {
		t.Fatalf("credential cleanup would target the host HOME: %q", got)
	}
	out, err := cmd.Output()
	if err != nil || !strings.HasPrefix(string(out), hostHome+"\n") {
		t.Fatalf("host process: %v (%s)", err, out)
	}
}

func TestHostConversationConfiguration(t *testing.T) {
	s := &localSandbox{id: "host-test", workspace: t.TempDir(), driver: "host"}
	if err := ConfigureConversationSandbox(t.Context(), s, t.TempDir()); err != nil {
		t.Fatalf("explicit host environment cannot open a conversation: %v", err)
	}
	ordinary := &localSandbox{workspace: t.TempDir()}
	if err := ConfigureConversationSandbox(t.Context(), ordinary, t.TempDir()); err == nil {
		t.Fatal("ordinary local execution silently became a host conversation")
	}
}

func TestHostModeRejectsCLIWithoutIndependentConfig(t *testing.T) {
	s := &localSandbox{workspace: t.TempDir(), driver: "host"}
	_, err := s.command(t.Context(), CommandSpec{Provider: AgentCLICursor, Argv: []string{"true"}}, nil)
	if err == nil {
		t.Fatal("host mode must not silently skip a CLI's conversation hooks/config")
	}
}

func TestHostConversationUsesExistingWorkspaceAndDesktopEnvironment(t *testing.T) {
	root, workspace, outside := t.TempDir(), t.TempDir(), t.TempDir()
	hostHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "codex")
	script := "#!/bin/sh\n" +
		`test "$HOME" = ` + shellSingleQuote(hostHome) + " || exit 11\n" +
		`test "$CODEX_HOME" = ` + shellSingleQuote(filepath.Join(root, "home", ".codex")) + " || exit 12\n" +
		`test "$AGENTFLOW_NATIVE_MODE" = host || exit 13` + "\n" +
		"printf workspace > ./workspace-proof\n" +
		"printf host > " + shellSingleQuote(filepath.Join(outside, "host-proof")) + "\n" +
		`printf '%s\n' '{"type":"result","result":"host-ok"}'` + "\n"
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTFLOW_CODEX_BIN", binary)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	spec := &domain.RunnerSandboxSpec{Profile: domain.SandboxProfile{Driver: domain.SandboxDriverNative}}
	factory := func(ctx context.Context, nativeRoot string) (Sandbox, func(), error) {
		s, err := OpenHostSandbox("host-conversation", workspace, spec.Profile)
		if err == nil {
			err = ConfigureConversationSandbox(ctx, s, nativeRoot)
		}
		return s, func() {}, err
	}
	pool := &ConversationProcessPool{}
	started, err := pool.Handle(ctx, root, workspace, spec, ConversationProcessRequest{
		Operation: "start", Command: &ConversationCommand{Provider: "codex", Argv: []string{"codex", "-"}},
	}, nil, factory)
	if err != nil {
		t.Fatal(err)
	}
	output := conversationPoll(t, pool, ctx, root, started.ID)
	if !strings.Contains(output, "host-ok") {
		t.Fatalf("host conversation failed: %s", output)
	}
	for _, file := range []string{filepath.Join(workspace, "workspace-proof"), filepath.Join(outside, "host-proof")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHostConstructorCannotReplaceDocker(t *testing.T) {
	_, err := OpenHostSandbox("docker", t.TempDir(), domain.SandboxProfile{Driver: domain.SandboxDriverDocker})
	if err == nil {
		t.Fatal("Docker profile silently ran on the host")
	}
}
