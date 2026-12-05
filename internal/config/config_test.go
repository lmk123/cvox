package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	// No config files: defaults only, tts/desktop off, project from cwd.
	tmpDir := t.TempDir()
	// Mock home dir to avoid reading the user's actual ~/.cvox.json.
	// os.UserHomeDir() reads HOME on Unix and USERPROFILE on Windows.
	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)

	cfg := Load(tmpDir)
	if cfg.Project != filepath.Base(tmpDir) {
		t.Errorf("Load: project = %q, want %q", cfg.Project, filepath.Base(tmpDir))
	}
	if cfg.TTS.Enabled {
		t.Error("Load: tts.enabled should be false by default")
	}
	if cfg.Desktop.Enabled {
		t.Error("Load: desktop.enabled should be false by default")
	}
	if !cfg.Hooks.Notification.Enabled {
		t.Error("Load: hooks.notification.enabled should be true by default")
	}
	if !cfg.Hooks.Stop.Enabled {
		t.Error("Load: hooks.stop.enabled should be true by default")
	}
	if cfg.Debug {
		t.Error("Load: debug should be false by default")
	}
}

func TestLoadDebugFromProjectConfig(t *testing.T) {
	tmpDir := t.TempDir()
	// Mock home dir to avoid reading the user's actual ~/.cvox.json.
	t.Setenv("HOME", tmpDir)
	t.Setenv("USERPROFILE", tmpDir)

	// debug is not written by WriteProject; it's hand-authored in .cvox.json.
	if err := os.WriteFile(filepath.Join(tmpDir, ".cvox.json"), []byte(`{"debug":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := Load(tmpDir)
	if !cfg.Debug {
		t.Error("Load: debug should be true from project config")
	}
}

func TestLoadWithProjectConfig(t *testing.T) {
	tmpDir := t.TempDir()
	notificationMsg := "test notification"
	stopMsg := "test stop"
	ttsEnabled := true
	desktopEnabled := false
	if err := WriteProject(tmpDir, ProjectInput{
		Project:         "testproj",
		NotificationMsg: &notificationMsg,
		StopMsg:         &stopMsg,
		TTSEnabled:      &ttsEnabled,
		DesktopEnabled:  &desktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	cfg := Load(tmpDir)
	if cfg.Project != "testproj" {
		t.Errorf("Load: project = %q, want testproj", cfg.Project)
	}
	if !cfg.TTS.Enabled {
		t.Error("Load: tts.enabled should be true from project config")
	}
	if cfg.Desktop.Enabled {
		t.Error("Load: desktop.enabled should be false from project config")
	}
	if cfg.Hooks.Notification.Message != "test notification" {
		t.Errorf("Load: notification message = %q, want test notification", cfg.Hooks.Notification.Message)
	}
	if cfg.Hooks.Stop.Message != "test stop" {
		t.Errorf("Load: stop message = %q, want test stop", cfg.Hooks.Stop.Message)
	}
}

func TestLoadWithGlobalConfig(t *testing.T) {
	tmpDir := t.TempDir()
	globalDir := t.TempDir()
	notificationMsg := "global notification"
	stopMsg := "global stop"
	ttsEnabled := false
	desktopEnabled := true
	if err := WriteProject(globalDir, ProjectInput{
		Project:         "", // not set: should fall back to cwd
		NotificationMsg: &notificationMsg,
		StopMsg:         &stopMsg,
		TTSEnabled:      &ttsEnabled,
		DesktopEnabled:  &desktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	// Mock home dir to point to globalDir.
	t.Setenv("HOME", globalDir)
	t.Setenv("USERPROFILE", globalDir)

	cfg := Load(tmpDir)
	if cfg.Project != filepath.Base(tmpDir) {
		// project name comes from cwd when not set in global config
		t.Errorf("Load: project = %q, want %q", cfg.Project, filepath.Base(tmpDir))
	}
	if cfg.TTS.Enabled {
		t.Error("Load: tts.enabled should be false from global config")
	}
	if !cfg.Desktop.Enabled {
		t.Error("Load: desktop.enabled should be true from global config")
	}
	if cfg.Hooks.Notification.Message != "global notification" {
		t.Errorf("Load: notification message = %q, want global notification", cfg.Hooks.Notification.Message)
	}
}

func TestLoadProjectOverridesGlobal(t *testing.T) {
	tmpDir := t.TempDir()
	globalDir := t.TempDir()
	globalNotificationMsg := "global notification"
	globalStopMsg := "global stop"
	globalTtsEnabled := false
	globalDesktopEnabled := true
	if err := WriteProject(globalDir, ProjectInput{
		Project:         "globalproj",
		NotificationMsg: &globalNotificationMsg,
		StopMsg:         &globalStopMsg,
		TTSEnabled:      &globalTtsEnabled,
		DesktopEnabled:  &globalDesktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	projNotificationMsg := "proj notification"
	projStopMsg := "proj stop"
	projTtsEnabled := true
	projDesktopEnabled := false
	if err := WriteProject(tmpDir, ProjectInput{
		Project:         "proj",
		NotificationMsg: &projNotificationMsg,
		StopMsg:         &projStopMsg,
		TTSEnabled:      &projTtsEnabled,
		DesktopEnabled:  &projDesktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	// Mock home dir to point to globalDir.
	t.Setenv("HOME", globalDir)
	t.Setenv("USERPROFILE", globalDir)

	cfg := Load(tmpDir)
	if cfg.Project != "proj" {
		t.Errorf("Load: project = %q, want proj", cfg.Project)
	}
	if !cfg.TTS.Enabled {
		t.Error("Load: tts.enabled should be true from project config (overrides global)")
	}
	if cfg.Desktop.Enabled {
		t.Error("Load: desktop.enabled should be false from project config (overrides global)")
	}
	if cfg.Hooks.Notification.Message != "proj notification" {
		t.Errorf("Load: notification message = %q, want proj notification", cfg.Hooks.Notification.Message)
	}
}

func TestWriteProjectPreservesUnknownKeys(t *testing.T) {
	tmpDir := t.TempDir()
	// Write a config with an unknown key.
	initial := []byte(`{"project":"old","unknownKey":"value"}`)
	if err := os.WriteFile(filepath.Join(tmpDir, ".cvox.json"), initial, 0o644); err != nil {
		t.Fatal(err)
	}
	notificationMsg := "new notification"
	stopMsg := "new stop"
	ttsEnabled := true
	desktopEnabled := false
	if err := WriteProject(tmpDir, ProjectInput{
		Project:         "new",
		NotificationMsg: &notificationMsg,
		StopMsg:         &stopMsg,
		TTSEnabled:      &ttsEnabled,
		DesktopEnabled:  &desktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(tmpDir, ".cvox.json"))
	if err != nil {
		t.Fatal(err)
	}
	contentStr := string(content)
	if !strings.Contains(contentStr, `"unknownKey": "value"`) {
		t.Error("WriteProject: unknown key should be preserved")
	}
	if !strings.Contains(contentStr, `"project": "new"`) {
		t.Error("WriteProject: project should be updated")
	}
}

func TestRemoveProject(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, ".cvox.json")
	if err := os.WriteFile(cfgPath, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !RemoveProject(tmpDir) {
		t.Error("RemoveProject: should return true when file existed")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Error("RemoveProject: file should be deleted")
	}
	if RemoveProject(tmpDir) {
		t.Error("RemoveProject: should return false when file didn't exist")
	}
}

func TestWriteProjectInheritsNilFields(t *testing.T) {
	tmpDir := t.TempDir()
	// Write with nil fields (inherit).
	if err := WriteProject(tmpDir, ProjectInput{
		Project: "testproj",
		// All other fields are nil → inherit.
	}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(tmpDir, ".cvox.json"))
	if err != nil {
		t.Fatal(err)
	}
	contentStr := string(content)
	// Only project should be written.
	if !strings.Contains(contentStr, `"project": "testproj"`) {
		t.Error("WriteProject: project should be written")
	}
	if strings.Contains(contentStr, `"hooks"`) {
		t.Error("WriteProject: hooks should not be written when nil")
	}
	if strings.Contains(contentStr, `"tts"`) {
		t.Error("WriteProject: tts should not be written when nil")
	}
	if strings.Contains(contentStr, `"desktop"`) {
		t.Error("WriteProject: desktop should not be written when nil")
	}
}

func TestWriteProjectDeletesInheritedFields(t *testing.T) {
	tmpDir := t.TempDir()
	// Start with a full config.
	notificationMsg := "old notification"
	stopMsg := "old stop"
	ttsEnabled := true
	desktopEnabled := true
	if err := WriteProject(tmpDir, ProjectInput{
		Project:         "testproj",
		NotificationMsg: &notificationMsg,
		StopMsg:         &stopMsg,
		TTSEnabled:      &ttsEnabled,
		DesktopEnabled:  &desktopEnabled,
	}); err != nil {
		t.Fatal(err)
	}
	// Re-run with nil fields (inherit) → should delete the explicit values.
	if err := WriteProject(tmpDir, ProjectInput{
		Project: "testproj",
		// All other fields nil → delete existing keys.
	}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(tmpDir, ".cvox.json"))
	if err != nil {
		t.Fatal(err)
	}
	contentStr := string(content)
	if !strings.Contains(contentStr, `"project": "testproj"`) {
		t.Error("WriteProject: project should remain")
	}
	if strings.Contains(contentStr, `"hooks"`) {
		t.Error("WriteProject: hooks should be deleted when nil (empty parent pruned)")
	}
	if strings.Contains(contentStr, `"tts"`) {
		t.Error("WriteProject: tts should be deleted when nil (empty parent pruned)")
	}
	if strings.Contains(contentStr, `"desktop"`) {
		t.Error("WriteProject: desktop should be deleted when nil (empty parent pruned)")
	}
}

// writeJSON writes content to dir/.cvox.json.
func writeJSON(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".cvox.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadLanguage(t *testing.T) {
	en, zh, ja := Locales["en"], Locales["zh-cn"], Locales["ja"]
	tests := []struct {
		name      string
		global    string // ~/.cvox.json content, "" = no file
		project   string // project .cvox.json content, "" = no file
		wantLang  string
		wantNotif string
		wantStop  string
	}{
		{"no language defaults to en", "", "", "en", en.Notification, en.Stop},
		{"project language picks templates", "", `{"language":"zh-cn"}`, "zh-cn", zh.Notification, zh.Stop},
		{"language is normalized", "", `{"language":"ja_JP"}`, "ja", ja.Notification, ja.Stop},
		{"unknown language falls back to en", "", `{"language":"fr"}`, "en", en.Notification, en.Stop},
		{"global language applies", `{"language":"ja"}`, "", "ja", ja.Notification, ja.Stop},
		{"project language overrides global", `{"language":"ja"}`, `{"language":"zh-cn"}`, "zh-cn", zh.Notification, zh.Stop},
		{
			"explicit message wins over language", "",
			`{"language":"zh-cn","hooks":{"stop":{"message":"done!"}}}`,
			"zh-cn", zh.Notification, "done!",
		},
		{
			"global message wins over project language",
			`{"hooks":{"notification":{"message":"global msg"}}}`, `{"language":"ja"}`,
			"ja", "global msg", ja.Stop,
		},
		{
			// ~/.cvox.json written by an older `cvox init --global` holds the
			// built-in templates verbatim; a project language replaces them.
			"legacy global templates yield to project language",
			`{"hooks":{"notification":{"message":"` + en.Notification + `"},"stop":{"message":"` + en.Stop + `"}}}`,
			`{"language":"zh-cn"}`,
			"zh-cn", zh.Notification, zh.Stop,
		},
		{
			"legacy global templates apply without a language below",
			`{"hooks":{"notification":{"message":"` + zh.Notification + `"},"stop":{"message":"` + zh.Stop + `"}}}`,
			`{"tts":{"enabled":true}}`,
			"en", zh.Notification, zh.Stop,
		},
		{
			"project templates win over its own language",
			"", `{"language":"en","hooks":{"stop":{"message":"` + ja.Stop + `"}}}`,
			"en", en.Notification, ja.Stop,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projDir := t.TempDir()
			homeDir := t.TempDir()
			t.Setenv("HOME", homeDir)
			t.Setenv("USERPROFILE", homeDir)
			if tt.global != "" {
				writeJSON(t, homeDir, tt.global)
			}
			if tt.project != "" {
				writeJSON(t, projDir, tt.project)
			}
			cfg := Load(projDir)
			if cfg.Language != tt.wantLang {
				t.Errorf("language = %q, want %q", cfg.Language, tt.wantLang)
			}
			if cfg.Hooks.Notification.Message != tt.wantNotif {
				t.Errorf("notification message = %q, want %q", cfg.Hooks.Notification.Message, tt.wantNotif)
			}
			if cfg.Hooks.Stop.Message != tt.wantStop {
				t.Errorf("stop message = %q, want %q", cfg.Hooks.Stop.Message, tt.wantStop)
			}
		})
	}
}

func TestWriteProjectLanguage(t *testing.T) {
	tmpDir := t.TempDir()
	lang := "zh-cn"
	tts := true
	if err := WriteProject(tmpDir, ProjectInput{Project: "p", Language: &lang, TTSEnabled: &tts}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(tmpDir, ".cvox.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"project\": \"p\",\n  \"language\": \"zh-cn\",\n  \"tts\": {\n    \"enabled\": true\n  }\n}\n"
	if string(content) != want {
		t.Errorf("WriteProject content = %q, want %q", content, want)
	}

	// A nil Language removes the key again.
	if err := WriteProject(tmpDir, ProjectInput{Project: "p", TTSEnabled: &tts}); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(filepath.Join(tmpDir, ".cvox.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), `"language"`) {
		t.Errorf("WriteProject: language should be deleted when nil, got %s", content)
	}
}

func TestReadPartialStrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".cvox.json")

	if p, err := ReadPartialStrict(path); p != nil || err != nil {
		t.Errorf("missing file: got (%v, %v), want (nil, nil)", p, err)
	}

	// An empty file (or a bare null) holds nothing to protect, so it counts as missing.
	for _, empty := range []string{"", " \n", "null", " null\n"} {
		writeJSON(t, dir, empty)
		if p, err := ReadPartialStrict(path); p != nil || err != nil {
			t.Errorf("empty file %q: got (%v, %v), want (nil, nil)", empty, p, err)
		}
	}

	writeJSON(t, dir, `{"project":"x","language":"ja"}`)
	p, err := ReadPartialStrict(path)
	if err != nil || p == nil || p.Language == nil || *p.Language != "ja" {
		t.Errorf("valid file: got (%v, %v), want language ja", p, err)
	}

	for _, bad := range []string{`{"project":"x",}`, `{"tts":{"enabled":"yes"}}`} {
		writeJSON(t, dir, bad)
		if _, err := ReadPartialStrict(path); err == nil {
			t.Errorf("ReadPartialStrict(%s): want error, got nil", bad)
		}
		if ReadPartial(path) != nil {
			t.Errorf("ReadPartial(%s): want nil (lenient)", bad)
		}
	}
}
