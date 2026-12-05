package cli

import (
	"reflect"
	"testing"

	"github.com/lmk123/cvox/internal/config"
)

// ja is a fake language detector for projectInput.
func ja() string { return "ja" }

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
			got := projectInput(tt.existing, nil, "dir", ja)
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
		if got := methodLabel(tt.tts, tt.desktop, nil); got != tt.want {
			t.Errorf("methodLabel(%s) = %q, want %q", formatInput(config.ProjectInput{TTSEnabled: tt.tts, DesktopEnabled: tt.desktop}), got, tt.want)
		}
	}
}

func TestProjectInputInheritsFromParent(t *testing.T) {
	zh := config.Locales["zh-cn"]
	parent := &config.Partial{
		Language: ptr("ko"),
		TTS:      &config.PartialToggle{Enabled: ptr(false)},
		Desktop:  &config.PartialToggle{Enabled: ptr(true)},
	}
	legacyParent := &config.Partial{
		Hooks: &config.PartialHooks{
			Notification: &config.PartialEvent{Message: ptr(zh.Notification)},
			Stop:         &config.PartialEvent{Message: ptr(zh.Stop)},
		},
	}
	customParent := &config.Partial{
		Hooks: &config.PartialHooks{Notification: &config.PartialEvent{Message: ptr("custom")}},
	}
	tests := []struct {
		name     string
		existing *config.Partial
		parent   *config.Partial
		want     config.ProjectInput
	}{
		{
			// A new file is committed and may run where ~/.cvox.json doesn't
			// exist, so it always gets every field; its language follows the
			// parent's, while the notification method is the default.
			name: "new file writes every field, language from parent", existing: nil, parent: parent,
			want: config.ProjectInput{Project: "dir", Language: ptr("ko"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "new file takes the language of legacy parent templates", existing: nil, parent: legacyParent,
			want: config.ProjectInput{Project: "dir", Language: ptr("zh-cn"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "new file normalizes the parent language", existing: nil, parent: &config.Partial{Language: ptr("ja_JP.UTF-8")},
			want: config.ProjectInput{Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "new file detects language when parent has only custom messages", existing: nil, parent: customParent,
			want: config.ProjectInput{Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "fields left out of an existing file keep inheriting", existing: &config.Partial{Project: ptr("p")}, parent: parent,
			want: config.ProjectInput{Project: "p"},
		},
		{
			name:     "fields the file sets win over parent",
			existing: &config.Partial{Language: ptr("en"), TTS: &config.PartialToggle{Enabled: ptr(true)}},
			parent:   parent,
			want:     config.ProjectInput{Project: "dir", Language: ptr("en"), TTSEnabled: ptr(true)},
		},
		{
			name: "fields parent doesn't set are filled", existing: &config.Partial{}, parent: &config.Partial{Language: ptr("ko")},
			want: config.ProjectInput{Project: "dir", TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "legacy parent templates count as a language", existing: &config.Partial{}, parent: legacyParent,
			want: config.ProjectInput{Project: "dir", TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "custom parent message is not a language", existing: &config.Partial{}, parent: customParent,
			want: config.ProjectInput{Project: "dir", Language: ptr("ja"), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			// Dropping the notification template would let the parent's custom
			// message take over that alert, so it stays; stop still migrates.
			name: "legacy template kept where parent has a custom message", parent: customParent,
			existing: &config.Partial{Hooks: legacyParent.Hooks},
			want:     config.ProjectInput{Project: "dir", Language: ptr("zh-cn"), NotificationMsg: ptr(zh.Notification), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			// apply only clears an inherited message that is the same event's
			// template, so a Stop template sitting in the parent's notification
			// slot overrides a project language: keep the project's own template.
			name: "parent message that is another event's template counts as custom",
			parent: &config.Partial{Hooks: &config.PartialHooks{
				Notification: &config.PartialEvent{Message: ptr(config.Locales["en"].Stop)},
			}},
			existing: &config.Partial{Hooks: legacyParent.Hooks},
			want:     config.ProjectInput{Project: "dir", Language: ptr("zh-cn"), NotificationMsg: ptr(zh.Notification), TTSEnabled: ptr(true), DesktopEnabled: ptr(false)},
		},
		{
			name: "own legacy templates still migrate", parent: parent,
			existing: &config.Partial{Hooks: legacyParent.Hooks},
			want:     config.ProjectInput{Project: "dir", Language: ptr("zh-cn")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := projectInput(tt.existing, tt.parent, "dir", ja)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("projectInput() = %s, want %s", formatInput(got), formatInput(tt.want))
			}
		})
	}
}

func TestMethodLabelInherited(t *testing.T) {
	parent := &config.Partial{
		TTS:     &config.PartialToggle{Enabled: ptr(false)},
		Desktop: &config.PartialToggle{Enabled: ptr(true)},
	}
	if got, want := methodLabel(nil, nil, parent), "desktop (inherited from ~/.cvox.json)"; got != want {
		t.Errorf("methodLabel = %q, want %q", got, want)
	}
	if got, want := methodLabel(ptr(true), nil, parent), "voice + desktop (partly inherited from ~/.cvox.json)"; got != want {
		t.Errorf("methodLabel = %q, want %q", got, want)
	}
	if got, want := languageLabel(nil, nil), "inherited from ~/.cvox.json"; got != want {
		t.Errorf("languageLabel(nil, nil) = %q, want %q", got, want)
	}
	if got, want := languageLabel(nil, &config.Partial{Language: ptr("ja")}), "ja (inherited from ~/.cvox.json)"; got != want {
		t.Errorf("languageLabel(nil, ja) = %q, want %q", got, want)
	}
	if got, want := languageLabel(ptr("en"), &config.Partial{Language: ptr("ja")}), "en"; got != want {
		t.Errorf("languageLabel(en, ja) = %q, want %q", got, want)
	}
	legacy := &config.Partial{Hooks: &config.PartialHooks{
		Stop: &config.PartialEvent{Message: ptr(config.Locales["ko"].Stop)},
	}}
	if got, want := languageLabel(nil, legacy), "ko (inherited from ~/.cvox.json)"; got != want {
		t.Errorf("languageLabel(nil, legacy ko) = %q, want %q", got, want)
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
		if got := languageLabel(&in, nil); got != want {
			t.Errorf("languageLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

// The language probe may spawn an OS command, so it only runs when its result
// is actually written.
func TestProjectInputDetectsLanguageOnlyWhenNeeded(t *testing.T) {
	zh := config.Locales["zh-cn"]
	legacy := &config.PartialHooks{
		Notification: &config.PartialEvent{Message: ptr(zh.Notification)},
		Stop:         &config.PartialEvent{Message: ptr(zh.Stop)},
	}
	tests := []struct {
		name     string
		existing *config.Partial
		parent   *config.Partial
		want     bool
	}{
		{name: "new file", existing: nil, want: true},
		{name: "new file with parent language", existing: nil, parent: &config.Partial{Language: ptr("ko")}, want: false},
		{name: "existing file without language", existing: &config.Partial{}, want: true},
		{name: "existing language", existing: &config.Partial{Language: ptr("ko")}, want: false},
		{name: "legacy templates", existing: &config.Partial{Hooks: legacy}, want: false},
		{name: "inherited from parent", existing: &config.Partial{}, parent: &config.Partial{Language: ptr("ko")}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			projectInput(tt.existing, tt.parent, "dir", func() string { called = true; return "ja" })
			if called != tt.want {
				t.Errorf("detectLang called = %v, want %v", called, tt.want)
			}
		})
	}
}
