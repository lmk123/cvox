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
//  1. background_tasks has a running background subagent: the session merely
//     paused and will be woken automatically when the subagent finishes. The
//     official hook docs describe background_tasks as exactly this
//     distinction. Background shells don't count: a dev server or a watcher
//     started in the background stays "running" for the rest of the session,
//     so muting on them would silence every later Stop.
//  2. The session is a Claude Desktop child session (started by another
//     session) and the turn that just ended was not started by the user. The
//     Stop payload of a Desktop child session carries no marker at all, so the
//     transcript is the only source: the first real user prompt of a child
//     session has `"turnOrigin":"host_synthetic"`, and the turn's own origin is
//     found by matching the Stop payload's prompt_id against the entries'
//     promptId. Only turns from a known automated origin (host_synthetic,
//     task_notification) are muted; "human", "sdk" (slash commands typed in
//     Claude Desktop) and any unknown origin alert. A turn that took in a
//     message the user may have typed mid-turn (a queued_command attachment
//     not from a known automated source) alerts too.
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
	if isChildSessionAutomatedTurn(input.TranscriptPath, input.PromptID) {
		return muteReasonChildSession
	}
	return ""
}

// hasRunningBackgroundTask reports whether the raw background_tasks value is an
// array containing a subagent entry whose status is "running". Only subagents
// are guaranteed to finish and wake the session; shells (dev servers,
// watchers) and unknown types may run forever, so they fail open. It is
// decoded here, separately from the rest of the payload, so an unexpected
// shape only disables this rule instead of failing the whole hook input decode.
func hasRunningBackgroundTask(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var tasks []struct {
		Type   string `json:"type"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &tasks); err != nil {
		return false
	}
	for _, t := range tasks {
		if t.Type == "subagent" && t.Status == "running" {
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

// automatedTurnOrigins are the turnOrigin values of turns the user didn't start
// in a child session. Anything else, including "sdk" (a slash command typed in
// Claude Desktop) and values not seen yet, alerts.
var automatedTurnOrigins = map[string]bool{
	"host_synthetic":    true,
	"task_notification": true,
}

var queuedCommandMarker = []byte(`"queued_command"`)

// automatedQueuedOrigins are the origin.kind values of messages injected into a
// running turn (queued_command attachments) that the user didn't send: a
// background task's notification and a subagent's message. A message the user
// types while the turn runs lands as a queued_command too; it has no origin or
// one not listed here, and it means the user is waiting on this turn.
var automatedQueuedOrigins = map[string]bool{
	"task-notification": true,
	"peer":              true,
}

// isUserQueuedMessage reports whether the line is a queued_command attachment
// that a known automated source did not send, i.e. one that may have come from
// the user. A line that doesn't decode as one is not.
func isUserQueuedMessage(line []byte) bool {
	var e struct {
		Type       string `json:"type"`
		Attachment struct {
			Type   string          `json:"type"`
			Origin json.RawMessage `json:"origin"`
		} `json:"attachment"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "attachment" ||
		e.Attachment.Type != "queued_command" {
		return false
	}
	var origin struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal(e.Attachment.Origin, &origin) // missing or odd origin: unknown kind
	return !automatedQueuedOrigins[origin.Kind]
}

// isChildSessionAutomatedTurn streams the transcript and reports whether it
// belongs to a Desktop child session whose turn promptID came from a known
// automated origin (automatedTurnOrigins) and took in no message the user may
// have typed mid-turn (isUserQueuedMessage). Main sessions stop reading at
// their first user prompt, near the top of the file; only child sessions scan
// on to the matching prompt and then through the rest of that turn, which is
// the tail of the file since Stop belongs to the latest turn.
func isChildSessionAutomatedTurn(path, promptID string) bool {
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
	matched := false
	for {
		line, err := r.ReadBytes('\n')
		switch {
		case len(line) == 0:
		case matched:
			if bytes.Contains(line, queuedCommandMarker) && isUserQueuedMessage(line) {
				return false
			}
		case bytes.Contains(line, userTypeMarker) &&
			(!seenFirstPrompt || bytes.Contains(line, promptMarker)):
			var e transcriptEntry
			if json.Unmarshal(line, &e) == nil && e.isUserPrompt() {
				if !seenFirstPrompt {
					if e.TurnOrigin != "host_synthetic" {
						return false // not a child session
					}
					seenFirstPrompt = true
				}
				if e.PromptID == promptID {
					if !automatedTurnOrigins[e.TurnOrigin] {
						return false
					}
					matched = true
				}
			}
		}
		if err != nil {
			if err != io.EOF {
				os.Stderr.WriteString("cvox: " + err.Error() + "\n")
				return false
			}
			return matched
		}
	}
}
