package cli

import (
	"reflect"
	"testing"

	"github.com/lmk123/cvox/internal/config"
)

func TestDefaultProjectName(t *testing.T) {
	tests := []struct {
		name   string
		cwd    string
		home   string
		global bool
		want   string
	}{
		{
			name:   "non-global uses cwd base",
			cwd:    "/Users/mica/projects/myproject",
			home:   "/Users/mica",
			global: false,
			want:   "myproject",
		},
		{
			name:   "global uses home base",
			cwd:    "/Users/mica/projects/myproject",
			home:   "/Users/mica",
			global: true,
			want:   "mica",
		},
		{
			name:   "global with nested home path",
			cwd:    "/Users/mica/projects/myproject",
			home:   "/home/alice",
			global: true,
			want:   "alice",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := defaultProjectName(tt.cwd, tt.home, tt.global)
			if got != tt.want {
				t.Errorf("defaultProjectName(%q, %q, %v) = %q, want %q",
					tt.cwd, tt.home, tt.global, got, tt.want)
			}
		})
	}
}

func TestProjectInput(t *testing.T) {
	zh := config.Locales["zh-cn"]
	tests := []struct {
		name     string
		existing *config.Partial
		want     config.ProjectInput
	}{
		{
			name:     "no existing file uses defaults",
			existing: nil,
			want: config.ProjectInput{
				Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false),
			},
		},
		{
			name:     "empty file uses defaults",
			existing: &config.Partial{},
			want: config.ProjectInput{
				Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false),
			},
		},
		{
			name: "existing values are kept",
			existing: &config.Partial{
				Project:  ptr("my app"),
				Language: ptr("ko"),
				Hooks: &config.PartialHooks{
					Notification: &config.PartialEvent{Message: ptr("custom notification")},
				},
				TTS:     &config.PartialToggle{Enabled: ptr(false)},
				Desktop: &config.PartialToggle{Enabled: ptr(true)},
			},
			want: config.ProjectInput{
				Project: "my app", Language: ptr("ko"), NotificationMsg: ptr("custom notification"),
				TTSEnabled: ptr(false), DesktopEnabled: ptr(true),
			},
		},
		{
			name: "missing fields are filled with defaults",
			existing: &config.Partial{
				TTS: &config.PartialToggle{Enabled: ptr(false)},
			},
			want: config.ProjectInput{
				Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(false), DesktopEnabled: ptr(false),
			},
		},
		{
			name: "legacy built-in templates migrate to language",
			existing: &config.Partial{
				Hooks: &config.PartialHooks{
					Notification: &config.PartialEvent{Message: ptr(zh.Notification)},
					Stop:         &config.PartialEvent{Message: ptr(zh.Stop)},
				},
			},
			want: config.ProjectInput{
				Project: "dir", Language: ptr("zh-cn"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false),
			},
		},
		{
			name: "legacy templates are kept when language is already set",
			existing: &config.Partial{
				Language: ptr("en"),
				Hooks: &config.PartialHooks{
					Notification: &config.PartialEvent{Message: ptr(zh.Notification)},
					Stop:         &config.PartialEvent{Message: ptr(zh.Stop)},
				},
			},
			want: config.ProjectInput{
				Project: "dir", Language: ptr("en"), NotificationMsg: ptr(zh.Notification), StopMsg: ptr(zh.Stop),
				TTSEnabled: ptr(true), DesktopEnabled: ptr(false),
			},
		},
		{
			name: "only one template message is not migrated",
			existing: &config.Partial{
				Hooks: &config.PartialHooks{
					Notification: &config.PartialEvent{Message: ptr(zh.Notification)},
					Stop:         &config.PartialEvent{Message: ptr("custom stop")},
				},
			},
			want: config.ProjectInput{
				Project: "dir", Language: ptr("ja"), NotificationMsg: ptr(zh.Notification), StopMsg: ptr("custom stop"),
				TTSEnabled: ptr(true), DesktopEnabled: ptr(false),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectInput(tt.existing, "dir", "ja")
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("projectInput() = %s, want %s", formatInput(got), formatInput(tt.want))
			}
		})
	}
}

// formatInput renders a ProjectInput with its pointers dereferenced, for
// readable test failures.
func formatInput(in config.ProjectInput) string {
	s := func(p *string) string {
		if p == nil {
			return "<nil>"
		}
		return *p
	}
	b := func(p *bool) string {
		if p == nil {
			return "<nil>"
		}
		if *p {
			return "true"
		}
		return "false"
	}
	return "{project=" + in.Project + " language=" + s(in.Language) +
		" notification=" + s(in.NotificationMsg) + " stop=" + s(in.StopMsg) +
		" tts=" + b(in.TTSEnabled) + " desktop=" + b(in.DesktopEnabled) + "}"
}

func TestMethodLabel(t *testing.T) {
	tests := []struct {
		tts, desktop *bool
		want         string
	}{
		{ptr(true), ptr(false), "voice"},
		{ptr(false), ptr(true), "desktop"},
		{ptr(true), ptr(true), "voice + desktop"},
		{ptr(false), ptr(false), "silent"},
		{nil, nil, "silent"},
	}
	for _, tt := range tests {
		if got := methodLabel(tt.tts, tt.desktop); got != tt.want {
			t.Errorf("methodLabel(%s) = %q, want %q", formatInput(config.ProjectInput{TTSEnabled: tt.tts, DesktopEnabled: tt.desktop}), got, tt.want)
		}
	}
}

func TestLanguageLabel(t *testing.T) {
	tests := map[string]string{
		"en":    "en",
		"zh-cn": "zh-cn",
		"zh_CN": `"zh_CN" → zh-cn`,
		"fr":    `"fr" → en`,
	}
	for in, want := range tests {
		if got := languageLabel(in); got != want {
			t.Errorf("languageLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
