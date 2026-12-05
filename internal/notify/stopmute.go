package notify

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// Built-in mute rules for the Stop path. A Stop event only deserves an alert
// when the session is really waiting on the user. Three cases are muted:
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
//  3. In any session, a turn from a known automated origin (with no user
//     message mid-turn, as in 2) that successfully started a local Claude
//     Desktop session in this project with wake_when_done: the new session will
//     wake this one when
//     its turn ends, so the user isn't needed yet. This is a parent session
//     driving a chain of child sessions (e.g. one review round after another):
//     each report wakes it, it starts the next round and stops. The turn that
//     only summarizes, relays a question or proposes a session card started
//     no waking session, so it alerts.
//
// turnOrigin is an undocumented internal field, so every rule fails open: an
// unreadable transcript, a missing field, broken JSON or no matching entry all
// mean "alert as usual". Better an extra sound than a missed one.
//
// Not verified: whether a running Desktop local child session shows up in the
// parent's background_tasks.
//
// Known gap in rule 3: Claude Desktop stops auto-waking a session after many
// session reports in a row with no user message; the report then waits for the
// user's next turn. If that happens right after a muted session_pending Stop
// (and the child's own Stop was muted as child_session), nothing alerts. The
// cap's value is not visible in the transcript, so cvox can't account for it.

const (
	muteReasonBackgroundTasks = "background_tasks"
	muteReasonChildSession    = "child_session"
	muteReasonSessionPending  = "session_pending"
)

// stopMuteReason returns why a Stop event should be muted, or "" to alert.
func stopMuteReason(input hookInput) string {
	if hasRunningBackgroundTask(input.BackgroundTasks) {
		return muteReasonBackgroundTasks
	}
	if input.TranscriptPath == "" || input.PromptID == "" {
		return ""
	}
	s := scanTurn(input.TranscriptPath, input.PromptID)
	switch {
	case !s.automatedTurn:
		return ""
	case s.childSession:
		return muteReasonChildSession
	case s.startedWakingSession:
		return muteReasonSessionPending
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

// transcriptEntry is the subset of a transcript JSONL line scanTurn needs to
// find user prompts and their origin. message.content stays raw so big prompts
// aren't fully decoded.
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

// automatedTurnOrigins are the turnOrigin values of turns the user didn't start:
// a host-injected event (a child session's brief, a side-session report) and a
// background task's notification. Anything else, including "sdk" (a slash
// command typed in Claude Desktop) and values not seen yet, alerts.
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

var startSessionMarker = []byte("start_session")

// startedSessionPrefix opens the result text of a start_session call that
// actually started a session. A refused call, or a proposal card the user has
// yet to start, reads differently.
const startedSessionPrefix = "Started session"

// isStartSessionTool reports whether a tool name is the start_session tool,
// bare or under an MCP server prefix (mcp__<server>__start_session). A name
// that merely ends in the same letters, such as restart_session, is not.
func isStartSessionTool(name string) bool {
	return name == "start_session" || strings.HasSuffix(name, "__start_session")
}

// wakingStartSessionIDs returns the tool_use ids of the start_session calls in
// an assistant line that asked to be woken when the new session's turn ends
// (input.wake_when_done == true). Only "assistant" entries count: other entry
// types (such as api-request-blob) repeat tool_use blocks. Only a plain local
// start in this project counts: target absent or "local", and no cwd, host or
// preset. A cloud session never wakes the one that started it, and the app
// doesn't wake it either for a session whose folder was never opened in Claude
// Desktop, which a start in another folder, on an SSH host or from a saved
// environment may be. cvox can't tell, so those starts fail open.
func wakingStartSessionIDs(line []byte) [][]byte {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type  string          `json:"type"`
				ID    string          `json:"id"`
				Name  string          `json:"name"`
				Input json.RawMessage `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "assistant" {
		return nil
	}
	var ids [][]byte
	for _, b := range e.Message.Content {
		if b.Type != "tool_use" || b.ID == "" || !isStartSessionTool(b.Name) {
			continue
		}
		var in struct {
			WakeWhenDone bool   `json:"wake_when_done"`
			Target       string `json:"target"`
			Cwd          string `json:"cwd"`
			Host         string `json:"host"`
			Preset       string `json:"preset"`
		}
		if json.Unmarshal(b.Input, &in) != nil || !in.WakeWhenDone {
			continue
		}
		localHere := (in.Target == "" || in.Target == "local") &&
			in.Cwd == "" && in.Host == "" && in.Preset == ""
		if localHere {
			ids = append(ids, []byte(b.ID))
		}
	}
	return ids
}

// startedSessionResult reports whether a user line carries a successful
// tool_result for one of the pending start_session tool_use ids: not an error,
// and its text opens with startedSessionPrefix.
func startedSessionResult(line []byte, pending [][]byte) bool {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Content []struct {
				Type      string          `json:"type"`
				ToolUseID string          `json:"tool_use_id"`
				IsError   bool            `json:"is_error"`
				Content   json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "user" {
		return false
	}
	for _, b := range e.Message.Content {
		if b.Type != "tool_result" || b.IsError || !containsID(pending, b.ToolUseID) {
			continue
		}
		if strings.HasPrefix(toolResultText(b.Content), startedSessionPrefix) {
			return true
		}
	}
	return false
}

// toolResultText returns a tool_result's text: the content itself when it is a
// string, else its first text block's text.
func toolResultText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		if b.Type == "text" {
			return b.Text
		}
	}
	return ""
}

func containsID(ids [][]byte, id string) bool {
	for _, x := range ids {
		if string(x) == id {
			return true
		}
	}
	return false
}

func containsAny(line []byte, markers [][]byte) bool {
	for _, m := range markers {
		if bytes.Contains(line, m) {
			return true
		}
	}
	return false
}

// turnScan is what scanTurn learns about the transcript and the turn that just
// ended. The zero value means "alert".
type turnScan struct {
	// childSession: the first real user prompt is host_synthetic, i.e. the
	// session was started by another Claude Desktop session.
	childSession bool
	// automatedTurn: the turn's prompt was found, came from a known automated
	// origin (automatedTurnOrigins) and the turn took in no message the user
	// may have typed mid-turn (isUserQueuedMessage).
	automatedTurn bool
	// startedWakingSession: the turn successfully started a session with
	// wake_when_done, which will wake this session when its turn ends.
	startedWakingSession bool
}

// scanTurn streams the transcript once for every transcript-based Stop rule.
// It notes whether the first real user prompt is host_synthetic, scans on to
// the prompt matching promptID, and then reads the rest of that turn, which is
// the tail of the file since Stop belongs to the latest turn. Before the match
// only lines holding the prompt id are decoded; after it, only lines holding a
// queued_command, a start_session call or the result of a pending one.
func scanTurn(path, promptID string) turnScan {
	f, err := os.Open(path)
	if err != nil {
		return turnScan{}
	}
	defer f.Close()

	// bufio.Reader instead of bufio.Scanner: lines holding pasted images can
	// exceed any fixed Scanner token limit.
	r := bufio.NewReaderSize(f, 64*1024)
	promptMarker := []byte(promptID)
	var s turnScan
	seenFirstPrompt := false
	matched := false
	var pending [][]byte // tool_use ids of waking start_session calls this turn
	for {
		line, err := r.ReadBytes('\n')
		switch {
		case len(line) == 0:
		case matched:
			if bytes.Contains(line, queuedCommandMarker) && isUserQueuedMessage(line) {
				return turnScan{}
			}
			if s.startedWakingSession {
				break // only a user message mid-turn can still change the answer
			}
			if bytes.Contains(line, startSessionMarker) {
				pending = append(pending, wakingStartSessionIDs(line)...)
			}
			if containsAny(line, pending) && startedSessionResult(line, pending) {
				s.startedWakingSession = true
			}
		case bytes.Contains(line, userTypeMarker) &&
			(!seenFirstPrompt || bytes.Contains(line, promptMarker)):
			var e transcriptEntry
			if json.Unmarshal(line, &e) == nil && e.isUserPrompt() {
				if !seenFirstPrompt {
					seenFirstPrompt = true
					s.childSession = e.TurnOrigin == "host_synthetic"
				}
				if e.PromptID == promptID {
					if !automatedTurnOrigins[e.TurnOrigin] {
						return turnScan{}
					}
					matched = true
				}
			}
		}
		if err != nil {
			if err != io.EOF {
				os.Stderr.WriteString("cvox: " + err.Error() + "\n")
				return turnScan{}
			}
			s.automatedTurn = matched
			return s
		}
	}
}
