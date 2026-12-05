package notify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteDebugLog(t *testing.T) {
	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, ".cvox.log")

	writeDebugLog(tmpDir, hookInput{
		HookEventName: "PermissionRequest",
		Cwd:           "/original/path", // input.Cwd is ignored; resolved cwd param is logged
		ToolName:      "Bash",
	}, "")

	content, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("writeDebugLog: log file not created: %v", err)
	}
	got := string(content)
	// Verify the resolved cwd (tmpDir) is logged, not input.Cwd.
	if strings.Contains(got, "muted=") {
		t.Errorf("writeDebugLog: unmuted event should not log muted=: %q", got)
	}
	for _, want := range []string{"PermissionRequest", "tool=Bash", "cwd=" + tmpDir} {
		if !strings.Contains(got, want) {
			t.Errorf("writeDebugLog: log %q missing %q", got, want)
		}
	}
	if strings.Contains(got, "/original/path") {
		t.Errorf("writeDebugLog: log should use resolved cwd, not input.Cwd: %q", got)
	}

	// A second event should append, not overwrite.
	writeDebugLog(tmpDir, hookInput{HookEventName: "Stop", Cwd: ""}, "child_session")
	content, err = os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	got = string(content)
	if !strings.Contains(got, "Stop tool= cwd="+tmpDir+" muted=child_session\n") {
		t.Errorf("writeDebugLog: expected muted reason on Stop line, got %q", got)
	}
	if !strings.Contains(got, "PermissionRequest") || !strings.Contains(got, "Stop") {
		t.Errorf("writeDebugLog: expected both events appended, got %q", got)
	}
	if lines := strings.Count(strings.TrimSpace(got), "\n") + 1; lines != 2 {
		t.Errorf("writeDebugLog: expected 2 log lines, got %d: %q", lines, got)
	}
}

func TestRunDebugLogMalformedAndMutedTool(t *testing.T) {
	// Debug on, both outputs off: nothing is spoken, only the log is written.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".cvox.json"), []byte(`{"debug":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(proj, ".cvox.log")

	// A syntax error (e.g. truncated stdin) still drops the whole event, unlike
	// a mistyped field.
	stop, _ := json.Marshal(map[string]any{"hook_event_name": "Stop", "cwd": proj})
	truncated := strings.TrimSuffix(string(stop), "}")
	if err := Run(strings.NewReader(truncated), proj, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("malformed payload should not be logged, stat err = %v", err)
	}

	payload, _ := json.Marshal(map[string]any{
		"hook_event_name": "PermissionRequest",
		"cwd":             proj,
		"tool_name":       "mcp__Claude_Browser__navigate",
	})
	if err := Run(strings.NewReader(string(payload)), proj, false); err != nil {
		t.Fatalf("Run: %v", err)
	}
	content, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(content)); !strings.HasSuffix(got, "tool=mcp__Claude_Browser__navigate cwd="+proj+" muted=tool") {
		t.Errorf("log = %q, want a PermissionRequest line ending in muted=tool", got)
	}
}
