package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentflow/internal/domain"
	"agentflow/internal/runtime"
)

func TestNativeModeConfiguration(t *testing.T) {
	for _, mode := range []string{"", "sandbox", "host", " host ", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			d, err := New(Config{ServerURL: "http://127.0.0.1:1", BootstrapToken: "fixture", NativeMode: mode,
				StatePath: filepath.Join(t.TempDir(), "state.json"), DefaultWorkspaceRoot: t.TempDir()})
			if mode == "invalid" {
				if err == nil {
					t.Fatal("accepted invalid native mode")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := strings.TrimSpace(mode)
			if want == "" {
				want = "sandbox"
			}
			if d.cfg.NativeMode != want {
				t.Fatalf("native mode = %q, want %q", d.cfg.NativeMode, want)
			}
		})
	}
}

func TestNativeModeSelectsHostOnlyWhenConfigured(t *testing.T) {
	for _, mode := range []string{"", "sandbox", "host"} {
		t.Run(mode, func(t *testing.T) {
			if mode != "host" && !runtime.NativeSandboxAvailable(domain.SandboxDriverNative) {
				t.Skip("OS sandbox unavailable")
			}
			d := &Daemon{cfg: Config{NativeMode: mode, DefaultWorkspaceRoot: t.TempDir()}}
			task := domain.RunnerTask{ID: "host-probe", Sandbox: domain.RunnerSandbox(domain.SandboxProfile{Driver: domain.SandboxDriverNative})}
			s, release, err := d.acquireTaskSandbox(t.Context(), task)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			driver := s.(interface{ Driver() string }).Driver()
			if (driver == "host") != (mode == "host") {
				t.Fatalf("native-mode %q created %q", mode, driver)
			}
			if task.Sandbox.Profile.Driver != domain.SandboxDriverNative {
				t.Fatal("changed the frozen task definition")
			}
		})
	}
}

// Explicit opt-in only: this probes the installed desktop application, without
// logging in, reading its tokens, or modifying a mini-program project.
func TestHostWechatIDEConnection(t *testing.T) {
	binary := os.Getenv("LOOPFORGE_TEST_WECHATIDE")
	if binary == "" {
		t.Skip("set LOOPFORGE_TEST_WECHATIDE to the installed wechatide CLI")
	}
	d := &Daemon{cfg: Config{NativeMode: "host", DefaultWorkspaceRoot: t.TempDir()}}
	task := domain.RunnerTask{ID: "wechat-status", Sandbox: domain.RunnerSandbox(domain.SandboxProfile{Driver: domain.SandboxDriverNative})}
	s, release, err := d.acquireTaskSandbox(t.Context(), task)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	command := runtime.WithCommandEnvironment(runtime.CommandSpec{
		Argv: []string{binary, "-c", "codex", "check_wechatide_status", "--skill-version", "0.3.9"},
	}, map[string]string{"HOME": t.TempDir()})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var stdout strings.Builder
	_, err = s.Exec(ctx, command, func(event domain.TelemetryEvent) {
		if event.Name == "process.stdout" {
			stdout.WriteString(event.Message)
			stdout.WriteByte('\n')
		}
	})
	if err != nil {
		t.Fatalf("WeChat IDE status command failed: %v", err)
	}
	var status struct {
		OK     bool `json:"ok"`
		Result struct {
			Success bool `json:"success"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &status); err != nil || !status.OK || !status.Result.Success {
		t.Fatal("WeChat IDE did not return success=true (response omitted to avoid logging account details)")
	}
}
