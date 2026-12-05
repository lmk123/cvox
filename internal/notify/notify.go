// Package notify processes a single Claude Code hook event from stdin and fires
// the configured voice and/or desktop notification.
package notify

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lmk123/cvox/internal/config"
)

// startable wraps an exec.Cmd so it can be started, waited on, and errors can be
// collected without holding the cmd itself in the closure.
type startable struct {
	cmd *exec.Cmd
}

func (s *startable) run() {
	if err := s.cmd.Run(); err != nil {
		os.Stderr.WriteString("cvox: " + err.Error() + "\n")
	}
}

// hookInput is the subset of the hook stdin payload cvox cares about.
type hookInput struct {
	HookEventName  string `json:"hook_event_name"`
	Cwd            string `json:"cwd"`
	ToolName       string `json:"tool_name"`
	TranscriptPath string `json:"transcript_path"`
	PromptID       string `json:"prompt_id"`
	// BackgroundTasks stays raw and is decoded by hasRunningBackgroundTask, so
	// an unexpected shape can't break decoding of the whole payload.
	BackgroundTasks json.RawMessage `json:"background_tasks"`
}

// eventKey maps a hook event name to the config section it drives, or "" if the
// event is one cvox ignores.
//
// PermissionRequest fires on permission prompts in both the CLI and the Claude
// Desktop app; it maps to the "notification" config. Stop maps to "stop".
func eventKey(hookEventName string) string {
	switch hookEventName {
	case "PermissionRequest":
		return "notification"
	case "Stop":
		return "stop"
	default:
		return ""
	}
}

// Run reads a hook event from r and dispatches notifications. cwdFallback is
// used when the payload omits cwd (typically the process working directory).
// stdinIsTTY short-circuits to a no-op when stdin is an interactive terminal,
// matching the TS guard that avoids hanging on a manual `cvox notify`.
func Run(r io.Reader, cwdFallback string, stdinIsTTY bool) error {
	if stdinIsTTY {
		return nil
	}

	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}

	var input hookInput
	if err := json.Unmarshal(raw, &input); err != nil {
		// A field with an unexpected type still leaves every other field
		// decoded; only the rule that needs the bad field loses its input.
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			return nil // malformed payload: stay silent, like the TS try/catch
		}
	}
	if input.HookEventName == "" {
		return nil
	}

	cwd := input.Cwd
	if cwd == "" {
		cwd = cwdFallback
	}
	cfg := config.Load(cwd)

	key := eventKey(input.HookEventName)

	var event config.HookEvent
	switch key {
	case "notification":
		event = cfg.Hooks.Notification
	case "stop":
		event = cfg.Hooks.Stop
	}
	wouldAlert := event.Enabled && (cfg.TTS.Enabled || cfg.Desktop.Enabled)

	// Built-in mute rules. Evaluated only when they matter (an alert would
	// fire, or debug mode wants to log the reason) so a silent project never
	// reads the transcript.
	muteReason := ""
	if wouldAlert || cfg.Debug {
		muteReason = muteReasonFor(key, input)
	}

	// In debug mode, log every received event (including ones cvox ignores or
	// mutes below) so users can see which hook fired for a given prompt.
	if cfg.Debug {
		writeDebugLog(cwd, input, muteReason)
	}

	if key == "" || muteReason != "" || !event.Enabled {
		return nil
	}

	message := strings.ReplaceAll(event.Message, "{project}", cfg.Project)

	dispatch(message, cfg)
	return nil
}

// writeDebugLog appends a single line describing the received event to
// <cwd>/.cvox.log. It records only the fields cvox parses (hook_event_name,
// tool_name, cwd), mirroring probe.cjs's compact mode, plus `muted=<reason>`
// when a built-in mute rule silenced the event. Best-effort: any error is
// written to stderr and never aborts notification handling.
func writeDebugLog(cwd string, input hookInput, muteReason string) {
	path := filepath.Join(cwd, ".cvox.log")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		os.Stderr.WriteString("cvox: " + err.Error() + "\n")
		return
	}
	defer f.Close()

	line := "[" + time.Now().Format("15:04:05") + "] " +
		input.HookEventName + " tool=" + input.ToolName + " cwd=" + cwd
	if muteReason != "" {
		line += " muted=" + muteReason
	}
	line += "\n"
	if _, err := f.WriteString(line); err != nil {
		os.Stderr.WriteString("cvox: " + err.Error() + "\n")
	}
}

// muteReasonFor returns why the event for key should stay silent under the
// built-in mute rules, or "" to alert.
func muteReasonFor(key string, input hookInput) string {
	switch key {
	case "notification":
		// Some tools (e.g. Claude Desktop's Preview tools) fire a
		// PermissionRequest hook but are auto-approved without ever prompting
		// the user. Stay silent for those to avoid spurious notification sounds.
		if input.ToolName != "" && IsToolMuted(input.ToolName) {
			return "tool"
		}
	case "stop":
		return stopMuteReason(input)
	}
	return ""
}

// dispatch fires the voice and desktop notifications concurrently (so the
// blocking `say` doesn't delay the desktop balloon) and waits for both. Any
// command error is written to stderr but never aborts the other.
func dispatch(message string, cfg config.Config) {
	var cmds []*startable
	if cfg.TTS.Enabled {
		if c := speakCmd(message); c != nil {
			cmds = append(cmds, &startable{cmd: c})
		}
	}
	if cfg.Desktop.Enabled {
		if c := desktopCmd("cvox", message); c != nil {
			cmds = append(cmds, &startable{cmd: c})
		}
	}

	var wg sync.WaitGroup
	for _, s := range cmds {
		wg.Add(1)
		go func(s *startable) {
			defer wg.Done()
			s.run()
		}(s)
	}
	wg.Wait()
}
