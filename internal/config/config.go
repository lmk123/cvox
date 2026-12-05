// Package config resolves cvox's effective configuration by merging three
// layers — built-in defaults, the global ~/.cvox.json, and the project
// .cvox.json — and reads/writes the project config file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tidwall/gjson"
	"github.com/tidwall/pretty"
	"github.com/tidwall/sjson"
)

// HookEvent is the resolved per-event configuration.
type HookEvent struct {
	Enabled bool
	Message string
}

// Toggle is a simple on/off section (tts, desktop).
type Toggle struct {
	Enabled bool
}

// Config is the fully resolved configuration after merging all layers.
type Config struct {
	Project string
	// Language picks the built-in message templates (see Locales) for any hook
	// event whose message is not set explicitly. Always a supported code after
	// Load (unknown values resolve to DefaultLanguage).
	Language string
	Hooks    struct {
		Notification HookEvent
		Stop         HookEvent
	}
	TTS     Toggle
	Desktop Toggle
	// Debug, when true, makes `cvox notify` append every received hook event to
	// <cwd>/.cvox.log for troubleshooting which events fire.
	Debug bool
}

// LocaleMessages maps a locale code to its notification/stop message templates.
type LocaleMessages struct {
	Notification string
	Stop         string
}

// DefaultLanguage is the language used when no layer sets one (or the value
// set is not supported).
const DefaultLanguage = "en"

// Locales holds the built-in message templates for each supported language,
// keyed by the value of the `language` config field.
var Locales = map[string]LocaleMessages{
	"en":    {Notification: "Claude Code needs permission, from {project}", Stop: "Claude Code task completed, from {project}"},
	"zh-cn": {Notification: "Claude Code 需要权限，来自 {project}", Stop: "Claude Code 任务完成，来自 {project}"},
	"ja":    {Notification: "Claude Code 権限が必要です、{project} より", Stop: "Claude Code タスクが完了しました、{project} より"},
	"ko":    {Notification: "Claude Code 권한이 필요합니다, {project} 에서", Stop: "Claude Code 작업이 완료되었습니다, {project} 에서"},
}

// defaults returns a fresh Config with the built-in defaults. tts/desktop both
// default to OFF: this is the opt-in mechanism — a project with no .cvox.json
// merges down to silence. Messages are left empty here and filled from the
// resolved language at the end of Load, so a `language` set in a higher layer
// can still change the built-in text.
func defaults() Config {
	var c Config
	c.Language = DefaultLanguage
	c.Hooks.Notification = HookEvent{Enabled: true}
	c.Hooks.Stop = HookEvent{Enabled: true}
	c.TTS = Toggle{Enabled: false}
	c.Desktop = Toggle{Enabled: false}
	c.Debug = false
	return c
}

// partial mirrors the on-disk .cvox.json schema with pointer fields, so a field
// that is absent from the file is nil and leaves the merged value untouched
// (replicating the TS deep-merge, where source keys override and missing keys
// are inherited).
type partial struct {
	Project  *string `json:"project"`
	Language *string `json:"language"`
	Hooks    *struct {
		Notification *partialEvent `json:"notification"`
		Stop         *partialEvent `json:"stop"`
	} `json:"hooks"`
	TTS     *partialToggle `json:"tts"`
	Desktop *partialToggle `json:"desktop"`
	Debug   *bool          `json:"debug"`
}

// Partial mirrors the on-disk .cvox.json schema with pointer fields.
// Exported for use by cli package to read existing config for default values.
type Partial = partial

// PartialHooks is the exported version of the nested Hooks struct in partial.
type PartialHooks = struct {
	Notification *PartialEvent `json:"notification"`
	Stop         *PartialEvent `json:"stop"`
}

type partialEvent struct {
	Enabled *bool   `json:"enabled"`
	Message *string `json:"message"`
}

// PartialEvent is the exported version of partialEvent.
type PartialEvent = partialEvent

type partialToggle struct {
	Enabled *bool `json:"enabled"`
}

// PartialToggle is the exported version of partialToggle.
type PartialToggle = partialToggle

// readPartial reads and parses a .cvox.json layer. Like the TS tryReadJson it is
// lenient: a missing or unparseable file yields nil (no error), so a corrupt
// .cvox.json simply doesn't contribute rather than aborting.
func readPartial(path string) *partial {
	p, err := ReadPartialStrict(path)
	if err != nil {
		return nil
	}
	return p
}

// ReadPartialStrict is the strict counterpart of ReadPartial for callers that
// are about to rewrite the file: a missing (or empty, whitespace-only) file
// yields (nil, nil), and so does a bare `null` document, which holds nothing
// either; but a file that exists with content that cannot be read or parsed is
// an error, so it is never mistaken for "empty" and overwritten.
func ReadPartialStrict(path string) (*Partial, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if trimmed := bytes.TrimSpace(content); len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	var p partial
	if err := json.Unmarshal(content, &p); err != nil {
		return nil, fmt.Errorf("%s is not a valid cvox config: %w", path, err)
	}
	return &p, nil
}

// ReadPartial reads and parses a .cvox.json layer, returning a Partial.
// It is lenient: a missing or unparseable file yields nil.
func ReadPartial(path string) *Partial {
	return readPartial(path)
}

func applyEvent(dst *HookEvent, src *partialEvent) {
	if src == nil {
		return
	}
	if src.Enabled != nil {
		dst.Enabled = *src.Enabled
	}
	if src.Message != nil {
		dst.Message = *src.Message
	}
}

// isBuiltinMessage reports whether msg is exactly one locale's built-in
// template for the event that field picks out.
func isBuiltinMessage(msg string, field func(LocaleMessages) string) bool {
	if msg == "" {
		return false
	}
	for _, m := range Locales {
		if msg == field(m) {
			return true
		}
	}
	return false
}

func apply(c *Config, p *partial) {
	if p == nil {
		return
	}
	if p.Project != nil {
		c.Project = *p.Project
	}
	if p.Language != nil {
		c.Language = *p.Language
		// A parent layer written by an older `cvox init` holds the built-in
		// templates verbatim (it predates `language`). Let this layer's language
		// replace them; custom (non-template) messages still win, and this
		// layer's own messages are applied right below.
		if isBuiltinMessage(c.Hooks.Notification.Message, func(m LocaleMessages) string { return m.Notification }) {
			c.Hooks.Notification.Message = ""
		}
		if isBuiltinMessage(c.Hooks.Stop.Message, func(m LocaleMessages) string { return m.Stop }) {
			c.Hooks.Stop.Message = ""
		}
	}
	if p.Hooks != nil {
		applyEvent(&c.Hooks.Notification, p.Hooks.Notification)
		applyEvent(&c.Hooks.Stop, p.Hooks.Stop)
	}
	if p.TTS != nil && p.TTS.Enabled != nil {
		c.TTS.Enabled = *p.TTS.Enabled
	}
	if p.Desktop != nil && p.Desktop.Enabled != nil {
		c.Desktop.Enabled = *p.Desktop.Enabled
	}
	if p.Debug != nil {
		c.Debug = *p.Debug
	}
}

// Load resolves the effective config for cwd: defaults → ~/.cvox.json → project
// .cvox.json. When project is still empty afterward it falls back to the
// directory name. The language is then normalized to a supported code, and any
// hook message not set explicitly by a layer comes from that language's
// built-in template — so an explicit message always wins over `language`.
func Load(cwd string) Config {
	c := defaults()

	if home, err := os.UserHomeDir(); err == nil {
		apply(&c, readPartial(filepath.Join(home, ".cvox.json")))
	}
	apply(&c, readPartial(filepath.Join(cwd, ".cvox.json")))

	if c.Project == "" {
		c.Project = filepath.Base(cwd)
	}
	c.Language = ResolveLanguage(c.Language)
	msgs := Locales[c.Language]
	if c.Hooks.Notification.Message == "" {
		c.Hooks.Notification.Message = msgs.Notification
	}
	if c.Hooks.Stop.Message == "" {
		c.Hooks.Stop.Message = msgs.Stop
	}
	return c
}

// ProjectInput is what WriteProject persists into a .cvox.json.
// Nil fields are not written: any existing value is removed from the file so it
// falls back to the parent layers.
type ProjectInput struct {
	Project         string
	Language        *string
	NotificationMsg *string
	StopMsg         *string
	TTSEnabled      *bool
	DesktopEnabled  *bool
}

// WriteProject writes (or updates) dir/.cvox.json with the given values. It sets
// only the specific leaf fields onto any existing file content — preserving
// unknown keys and key order, matching the TS deep-merge-onto-existing — then
// pretty-prints with 2-space indentation and a trailing newline.
//
// Nil fields in ProjectInput mean "inherit": any existing value for that field
// is deleted so it falls back to the parent layers (defaults → ~/.cvox.json),
// rather than being left behind. Parent objects that become empty as a result
// (hooks.notification, hooks.stop, hooks, tts, desktop) are pruned so the file
// is left clean instead of holding empty `{}` husks.
//
// Note the written shape deliberately omits hooks.*.enabled (the message is the
// only per-event field WriteProject handles), mirroring the original.
func WriteProject(dir string, in ProjectInput) error {
	path := filepath.Join(dir, ".cvox.json")

	raw := []byte("{}")
	if existing, err := os.ReadFile(path); err == nil && json.Valid(existing) {
		raw = existing
	}

	var err error
	set := func(p string, v any) {
		if err != nil {
			return
		}
		raw, err = sjson.SetBytes(raw, p, v)
	}
	// del removes a leaf; non-existent paths are a no-op (sjson returns the
	// input unchanged), so it is safe to call unconditionally for nil fields.
	del := func(p string) {
		if err != nil {
			return
		}
		raw, err = sjson.DeleteBytes(raw, p)
	}
	// pruneIfEmpty deletes p only when it holds an empty object, so we don't
	// disturb unknown sibling keys the user may have added.
	pruneIfEmpty := func(p string) {
		if err != nil {
			return
		}
		res := gjson.GetBytes(raw, p)
		if res.Exists() && res.IsObject() && len(res.Map()) == 0 {
			raw, err = sjson.DeleteBytes(raw, p)
		}
	}

	set("project", in.Project)
	if in.Language != nil {
		set("language", *in.Language)
	} else {
		del("language")
	}
	if in.NotificationMsg != nil {
		set("hooks.notification.message", *in.NotificationMsg)
	} else {
		del("hooks.notification.message")
	}
	if in.StopMsg != nil {
		set("hooks.stop.message", *in.StopMsg)
	} else {
		del("hooks.stop.message")
	}
	if in.TTSEnabled != nil {
		set("tts.enabled", *in.TTSEnabled)
	} else {
		del("tts.enabled")
	}
	if in.DesktopEnabled != nil {
		set("desktop.enabled", *in.DesktopEnabled)
	} else {
		del("desktop.enabled")
	}
	// Prune containers emptied by the deletions above (children before parent).
	pruneIfEmpty("hooks.notification")
	pruneIfEmpty("hooks.stop")
	pruneIfEmpty("hooks")
	pruneIfEmpty("tts")
	pruneIfEmpty("desktop")
	if err != nil {
		return err
	}

	formatted := pretty.PrettyOptions(raw, &pretty.Options{Indent: "  ", SortKeys: false})
	return os.WriteFile(path, formatted, 0o644)
}

// RemoveProject deletes dir/.cvox.json, returning true if a file was removed.
func RemoveProject(dir string) bool {
	return os.Remove(filepath.Join(dir, ".cvox.json")) == nil
}
