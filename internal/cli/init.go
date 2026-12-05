// Package cli implements the three cvox commands: init, notify, and remove.
package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/lmk123/cvox/internal/config"
	"github.com/lmk123/cvox/internal/hooks"
	"github.com/lmk123/cvox/internal/settings"
)

// ptr returns a pointer to v.
func ptr[T any](v T) *T {
	return &v
}

// projectInput decides what `cvox init` writes to .cvox.json, without asking
// anything. Every field already present in the existing file is kept as is, so
// re-running init never clobbers hand edits; missing fields get the defaults:
// project = defaultName, language = detectLang(), voice on, desktop off.
// detectLang is only called when that default is actually written, since it
// may spawn an OS command.
//
// parent is the layer the file inherits from (~/.cvox.json for a project init,
// nil for --global). When the file already exists, a field it leaves out that
// parent sets stays left out, so it keeps inheriting: that is how older init
// versions wrote an "Inherit" choice, and how a user falls back to the parent
// by deleting a field. `project` is the exception: it is always filled with
// defaultName, because the parent's project names the home directory (it is
// what `cvox init --global` writes), not this project. A brand-new file always
// gets every field written, since it is committed and travels to machines that
// have no ~/.cvox.json; its language is the parent's when parent sets one (the
// user already chose it), and the OS-detected one otherwise.
//
// Legacy migration: older versions of init wrote the full built-in message
// templates into hooks.*.message instead of a language. When the file has no
// language and both messages exactly match one locale's templates, they are
// dropped in favour of `language: <that locale>`. Custom messages are kept, and
// so is a template whose event has a custom message in parent: dropping it
// would let that parent message take over the alert.
func projectInput(existing, parent *config.Partial, defaultName string, detectLang func() string) config.ProjectInput {
	in := config.ProjectInput{
		Project:        defaultName,
		TTSEnabled:     ptr(true),
		DesktopEnabled: ptr(false),
	}
	if parent == nil {
		parent = &config.Partial{}
	}
	if existing == nil {
		if code, ok := parentLanguage(parent); ok {
			in.Language = ptr(config.ResolveLanguage(code))
		} else {
			in.Language = ptr(detectLang())
		}
		return in
	}
	if existing.Project != nil {
		in.Project = *existing.Project
	}
	if existing.Hooks != nil {
		if existing.Hooks.Notification != nil {
			in.NotificationMsg = existing.Hooks.Notification.Message
		}
		if existing.Hooks.Stop != nil {
			in.StopMsg = existing.Hooks.Stop.Message
		}
	}
	if existing.Language != nil {
		in.Language = existing.Language
	} else if code, ok := legacyLanguage(in.NotificationMsg, in.StopMsg); ok {
		in.Language = ptr(code)
		// A custom parent message is only overridden by the project's own
		// message, not by its language, so keep that event's template.
		if !hasCustomMessage(parentNotification(parent), notificationTemplate) {
			in.NotificationMsg = nil
		}
		if !hasCustomMessage(parentStop(parent), stopTemplate) {
			in.StopMsg = nil
		}
	} else if _, ok := parentLanguage(parent); !ok {
		in.Language = ptr(detectLang())
	}
	if existing.TTS != nil && existing.TTS.Enabled != nil {
		in.TTSEnabled = existing.TTS.Enabled
	} else if parent.TTS != nil && parent.TTS.Enabled != nil {
		in.TTSEnabled = nil
	}
	if existing.Desktop != nil && existing.Desktop.Enabled != nil {
		in.DesktopEnabled = existing.Desktop.Enabled
	} else if parent.Desktop != nil && parent.Desktop.Enabled != nil {
		in.DesktopEnabled = nil
	}
	return in
}

// parentLanguage reports the language the parent layer gives the built-in
// messages: its `language`, or (written by an older init) the locale of a
// built-in template it holds verbatim, which a project `language` would
// replace. ok is false when the parent decides no language.
func parentLanguage(p *config.Partial) (code string, ok bool) {
	if p == nil {
		return "", false
	}
	if p.Language != nil {
		return *p.Language, true
	}
	if p.Hooks == nil {
		return "", false
	}
	for code, m := range config.Locales {
		if p.Hooks.Notification != nil && p.Hooks.Notification.Message != nil && *p.Hooks.Notification.Message == m.Notification {
			return code, true
		}
	}
	for code, m := range config.Locales {
		if p.Hooks.Stop != nil && p.Hooks.Stop.Message != nil && *p.Hooks.Stop.Message == m.Stop {
			return code, true
		}
	}
	return "", false
}

func parentNotification(p *config.Partial) *config.PartialEvent {
	if p.Hooks == nil {
		return nil
	}
	return p.Hooks.Notification
}

func parentStop(p *config.Partial) *config.PartialEvent {
	if p.Hooks == nil {
		return nil
	}
	return p.Hooks.Stop
}

func notificationTemplate(m config.LocaleMessages) string { return m.Notification }
func stopTemplate(m config.LocaleMessages) string         { return m.Stop }

// hasCustomMessage reports whether ev sets a message that is not one of the
// built-in templates for its event (field picks the event's template). Like
// config.apply, only a template of the same event counts: that is what a
// project `language` replaces, so anything else keeps overriding it.
func hasCustomMessage(ev *config.PartialEvent, field func(config.LocaleMessages) string) bool {
	if ev == nil || ev.Message == nil || *ev.Message == "" {
		return false
	}
	for _, m := range config.Locales {
		if *ev.Message == field(m) {
			return false
		}
	}
	return true
}

// legacyLanguage reports which locale's built-in templates the two messages
// are, if both are set and match the same locale exactly.
func legacyLanguage(notification, stop *string) (string, bool) {
	if notification == nil || stop == nil {
		return "", false
	}
	for code, msgs := range config.Locales {
		if *notification == msgs.Notification && *stop == msgs.Stop {
			return code, true
		}
	}
	return "", false
}

// languageLabel describes the language for init's summary line. It shows the
// language that actually takes effect, plus the raw value when the file holds
// a locale-style or unsupported value (e.g. "fr → en"). A nil lang means the
// file leaves it to ~/.cvox.json, whose language is shown when it sets one
// (directly or through legacy built-in templates).
func languageLabel(lang *string, parent *config.Partial) string {
	if lang != nil {
		return resolvedLabel(*lang)
	}
	if code, ok := parentLanguage(parent); ok {
		return resolvedLabel(code) + " (inherited from ~/.cvox.json)"
	}
	return "inherited from ~/.cvox.json"
}

func resolvedLabel(lang string) string {
	resolved := config.ResolveLanguage(lang)
	if resolved == lang {
		return lang
	}
	return fmt.Sprintf("%q → %s", lang, resolved)
}

// methodLabel describes the notification method for init's summary line. A
// nil tts/desktop is inherited, so its value is taken from parent (when set).
func methodLabel(tts, desktop *bool, parent *config.Partial) string {
	inherited := 0
	if parent != nil {
		if tts == nil && parent.TTS != nil && parent.TTS.Enabled != nil {
			tts = parent.TTS.Enabled
			inherited++
		}
		if desktop == nil && parent.Desktop != nil && parent.Desktop.Enabled != nil {
			desktop = parent.Desktop.Enabled
			inherited++
		}
	}
	label := method(tts != nil && *tts, desktop != nil && *desktop)
	switch inherited {
	case 1:
		label += " (partly inherited from ~/.cvox.json)"
	case 2:
		label += " (inherited from ~/.cvox.json)"
	}
	return label
}

func method(t, d bool) string {
	switch {
	case t && d:
		return "voice + desktop"
	case t:
		return "voice"
	case d:
		return "desktop"
	default:
		return "silent"
	}
}

// defaultProjectName picks the project name init writes for a new .cvox.json.
// For --global the config and hooks live in the home directory, so the name
// should match the home dir's base (typically the username) rather than the
// current directory.
func defaultProjectName(cwd, home string, global bool) string {
	if global {
		return filepath.Base(home)
	}
	return filepath.Base(cwd)
}

// Init sets up cvox for the current project or globally.
func Init(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	global := fs.Bool("global", false, "Write .cvox.json to the home directory (all projects speak)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// For --global the config and hooks live in the home directory; resolve it
	// once here so both the default project name and the .cvox.json location use it.
	var home string
	if *global {
		home, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("failed to get home directory: %w", err)
		}
	}

	configDir := cwd
	if *global {
		configDir = home
	}
	configPath := filepath.Join(configDir, ".cvox.json")

	// Init keeps every field of an existing .cvox.json, so a file it cannot
	// parse (a hand-edit typo, a wrong-typed field) must abort before anything
	// is written — otherwise it would be silently replaced by defaults.
	existing, err := config.ReadPartialStrict(configPath)
	if err != nil {
		return fmt.Errorf("%w\nRefusing to overwrite it. Please fix it (or remove it) and re-run cvox init", err)
	}

	// Read the global settings before writing anything so a corrupt
	// ~/.claude/settings.json aborts up front. Crucially we NEVER write on a
	// parse error — that would overwrite (and destroy) the user's unrelated
	// Claude config.
	settingsPath, err := settings.GetSettingsPath(true, "")
	if err != nil {
		return err
	}
	raw, err := settings.Read(settingsPath)
	if err != nil {
		if settings.IsParseError(err) {
			fmt.Fprintln(os.Stderr, "cvox:", err)
			fmt.Fprintln(os.Stderr, "cvox: Refusing to overwrite it. Please fix the JSON (or remove the file) and re-run cvox init.")
			os.Exit(1)
		}
		return err
	}

	// For a project init, ~/.cvox.json is the layer the file inherits from
	// (skipped when the project dir is the home dir itself, where both are the
	// same file). Read leniently, like Load: it is only consulted, never written.
	var parent *config.Partial
	if !*global {
		if h, err := os.UserHomeDir(); err == nil {
			if gp := filepath.Join(h, ".cvox.json"); filepath.Clean(gp) != filepath.Clean(configPath) {
				parent = config.ReadPartial(gp)
			}
		}
	}

	// No prompts: keep whatever the existing .cvox.json already says and fill
	// the rest with defaults (language inferred from the OS).
	input := projectInput(
		existing,
		parent,
		defaultProjectName(cwd, home, *global),
		config.DetectLanguage,
	)

	// Inject hooks. Hooks are always written to the global ~/.claude/settings.json
	// because it is machine-level; a single install covers every project and every
	// git worktree (worktrees don't check out .gitignored settings.local.json).
	cvoxHooks := hooks.Generate()
	merged, err := settings.MergeHooks(raw, cvoxHooks)
	if err != nil {
		return err
	}
	if err := settings.Write(settingsPath, merged); err != nil {
		return err
	}

	// Lazy cleanup: early versions wrote hooks to the project's
	// .claude/settings.local.json. If this project still has a legacy hook, the
	// main checkout would "global + local" double-speak (worktrees are fine
	// because they don't have the file). Strip the project's cvox hooks by marker
	// (only cvox's own hooks are touched). Best-effort: if local settings are
	// corrupt we skip cleanup and warn, but the global install is already done.
	localSettingsPath, err := settings.GetSettingsPath(false, cwd)
	if err != nil {
		return err
	}
	var hadLocalHook bool
	localRaw, err := settings.Read(localSettingsPath)
	if err == nil {
		cleaned, err := settings.RemoveHooks(localRaw)
		if err == nil {
			hadLocalHook = string(cleaned) != string(localRaw)
			if hadLocalHook {
				if err := settings.Write(localSettingsPath, cleaned); err != nil {
					return err
				}
			}
		} else if settings.IsParseError(err) {
			fmt.Fprintf(os.Stderr, "cvox: Skipped legacy-hook cleanup — %s is not valid JSON. Fix it manually if this project double-speaks.\n", localSettingsPath)
		} else {
			return err
		}
	}

	if err := config.WriteProject(configDir, input); err != nil {
		return err
	}

	scope := "all projects"
	if !*global {
		scope = input.Project
	}
	fmt.Println("cvox: Hooks installed globally →", settingsPath)
	fmt.Println("  - Notify on permission prompt")
	fmt.Println("  - Notify on task completion")
	if hadLocalHook {
		fmt.Println("cvox: Removed legacy hooks from", localSettingsPath)
	}
	fmt.Printf("cvox: Wrote .cvox.json for %s → %s (language: %s, %s)\n",
		scope, configPath, languageLabel(input.Language, parent), methodLabel(input.TTSEnabled, input.DesktopEnabled, parent))
	fmt.Println("  Edit it to change the language, messages, or notification method.")
	return nil
}
