package notify

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
)

// Built-in mute rules for the Stop path. A Stop event only deserves an alert
// when the session is really waiting on the user. Two cases are muted:
//
//  1. background_tasks has an entry with status "running": the session merely
//     paused and will be woken automatically when the background work (a
//     background subagent, a background shell, ...) finishes. The official hook
//     docs describe background_tasks as exactly this distinction.
//  2. The session is a Claude Desktop child session (started by another
//     session) and the turn that just ended was not started by the user. The
//     Stop payload of a Desktop child session carries no marker at all, so the
//     transcript is the only source: the first real user prompt of a child
//     session has `"turnOrigin":"host_synthetic"`, and the turn's own origin is
//     found by matching the Stop payload's prompt_id against the entries'
//     promptId. Only `"turnOrigin":"human"` turns alert.
//
// turnOrigin is an undocumented internal field, so every rule fails open: an
// unreadable transcript, a missing field, broken JSON or no matching entry all
// mean "alert as usual". Better an extra sound than a missed one.
//
// Not verified: whether a running Desktop local child session shows up in the
// parent's background_tasks.

const (
	muteReasonBackgroundTasks = "background_tasks"
	muteReasonChildSession    = "child_session"
)

// stopMuteReason returns why a Stop event should be muted, or "" to alert.
func stopMuteReason(input hookInput) string {
	if hasRunningBackgroundTask(input.BackgroundTasks) {
		return muteReasonBackgroundTasks
	}
	if input.TranscriptPath == "" || input.PromptID == "" {
		return ""
	}
	if isChildSessionNonHumanTurn(input.TranscriptPath, input.PromptID) {
		return muteReasonChildSession
	}
	return ""
}

// hasRunningBackgroundTask reports whether the raw background_tasks value is an
// array containing an entry whose status is "running". It is decoded here,
// separately from the rest of the payload, so an unexpected shape only disables
// this rule instead of failing the whole hook input decode.
func hasRunningBackgroundTask(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var tasks []struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &tasks); err != nil {
		return false
	}
	for _, t := range tasks {
		if t.Status == "running" {
			return true
		}
	}
	return false
}

// transcriptEntry is the subset of a transcript JSONL line the child-session
// rule needs. message.content stays raw so big prompts aren't fully decoded.
type transcriptEntry struct {
	Type       string `json:"type"`
	IsMeta     bool   `json:"isMeta"`
	TurnOrigin string `json:"turnOrigin"`
	PromptID   string `json:"promptId"`
	Message    struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// isUserPrompt reports whether the entry is a real user prompt: a "user" entry
// that is neither a meta entry nor a tool_result carrier.
func (e *transcriptEntry) isUserPrompt() bool {
	if e.Type != "user" || e.IsMeta {
		return false
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	// String content (or anything that isn't an array of blocks) is a prompt.
	if err := json.Unmarshal(e.Message.Content, &blocks); err != nil {
		return true
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

var userTypeMarker = []byte(`"user"`)

// isChildSessionNonHumanTurn streams the transcript and reports whether it
// belongs to a Desktop child session whose turn promptID was not started by a
// human. Main sessions stop reading at their first user prompt, near the top
// of the file; only child sessions scan on for the matching prompt.
func isChildSessionNonHumanTurn(path, promptID string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()

	// bufio.Reader instead of bufio.Scanner: lines holding pasted images can
	// exceed any fixed Scanner token limit.
	r := bufio.NewReaderSize(f, 64*1024)
	promptMarker := []byte(promptID)
	seenFirstPrompt := false
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && bytes.Contains(line, userTypeMarker) &&
			(!seenFirstPrompt || bytes.Contains(line, promptMarker)) {
			var e transcriptEntry
			if json.Unmarshal(line, &e) == nil && e.isUserPrompt() {
				if !seenFirstPrompt {
					if e.TurnOrigin != "host_synthetic" {
						return false // not a child session
					}
					seenFirstPrompt = true
				}
				if e.PromptID == promptID {
					return e.TurnOrigin != "" && e.TurnOrigin != "human"
				}
			}
		}
		if err != nil {
			if err != io.EOF {
				os.Stderr.WriteString("cvox: " + err.Error() + "\n")
			}
			return false
		}
	}
}
