package notify

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Transcript line builders mirroring the real Claude Code JSONL shapes.

func userPrompt(origin, promptID, text string) string {
	b, _ := json.Marshal(map[string]any{
		"type":       "user",
		"turnOrigin": origin,
		"promptId":   promptID,
		"message":    map[string]any{"role": "user", "content": text},
	})
	return string(b)
}

func userPromptBlocks(origin, promptID, text string) string {
	b, _ := json.Marshal(map[string]any{
		"type":       "user",
		"turnOrigin": origin,
		"promptId":   promptID,
		"message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": text},
		}},
	})
	return string(b)
}

func toolResult(promptID string) string {
	b, _ := json.Marshal(map[string]any{
		"type":     "user",
		"promptId": promptID,
		"message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": "ok"},
		}},
	})
	return string(b)
}

func metaEntry(origin, promptID string) string {
	b, _ := json.Marshal(map[string]any{
		"type":       "user",
		"isMeta":     true,
		"turnOrigin": origin,
		"promptId":   promptID,
		"message":    map[string]any{"role": "user", "content": "<local-command-caveat>"},
	})
	return string(b)
}

func assistantEntry(text string) string {
	b, _ := json.Marshal(map[string]any{
		"type":    "assistant",
		"message": map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "text", "text": text}}},
	})
	return string(b)
}

// queuedCommand is a message injected into a running turn. origin nil means no
// origin field, as a message the user typed mid-turn may look.
func queuedCommand(origin map[string]any, prompt string) string {
	a := map[string]any{"type": "queued_command", "prompt": prompt, "commandMode": "prompt"}
	if origin != nil {
		a["origin"] = origin
	}
	b, _ := json.Marshal(map[string]any{"type": "attachment", "attachment": a})
	return string(b)
}

// startSessionUse is an assistant line calling start_session. wake nil leaves
// wake_when_done out; otherwise it is written as given (any JSON value).
func startSessionUse(id string, wake any) string {
	return toolUseLine("assistant", id, "mcp__ccd_session__start_session", wake)
}

func toolUseLine(entryType, id, name string, wake any) string {
	input := map[string]any{"initiation": "user_asked", "context": "fresh", "title": "Round 2", "prompt": "review the PR"}
	if wake != nil {
		input["wake_when_done"] = wake
	}
	b, _ := json.Marshal(map[string]any{
		"type": entryType,
		"message": map[string]any{"role": "assistant", "content": []any{
			map[string]any{"type": "text", "text": "Starting the next round."},
			map[string]any{"type": "tool_use", "id": id, "name": name, "input": input},
		}},
	})
	return string(b)
}

// toolResultFor is a user line carrying the tool_result for tool_use id, its
// content an array of text blocks as start_session returns it.
func toolResultFor(promptID, id, text string, isError bool) string {
	b, _ := json.Marshal(map[string]any{
		"type":     "user",
		"promptId": promptID,
		"message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": isError,
				"content": []any{map[string]any{"type": "text", "text": text}}},
		}},
	})
	return string(b)
}

const startedText = `Started session "Round 2" (session_id: local_123, name: round-2). It runs on its own; you get a note here when its turn ends.`

func writeTranscript(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "transcript.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const childBrief = "<system-reminder>...</system-reminder>\nBackground (from the session that started this one): do X"

func TestHasRunningBackgroundTask(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"missing", "", false},
		{"null", "null", false},
		{"empty array", "[]", false},
		{"running subagent", `[{"id":"a1","type":"subagent","status":"running","agent_type":"general-purpose"}]`, true},
		// A background shell may be a dev server that never exits: fail open.
		{"running shell", `[{"id":"b1","type":"shell","status":"running","command":"sleep 60"}]`, false},
		{"running unknown type", `[{"id":"x1","type":"monitor","status":"running"}]`, false},
		{"running without type", `[{"id":"x1","status":"running"}]`, false},
		{"completed only", `[{"id":"a1","type":"subagent","status":"completed"},{"id":"b2","type":"shell","status":"failed"}]`, false},
		{"running subagent among shells", `[{"id":"b1","type":"shell","status":"running"},{"id":"a2","type":"subagent","status":"running"}]`, true},
		{"wrong shape object", `{"status":"running"}`, false},
		{"wrong shape string", `"running"`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hasRunningBackgroundTask(json.RawMessage(c.raw)); got != c.want {
				t.Errorf("hasRunningBackgroundTask(%s) = %v, want %v", c.raw, got, c.want)
			}
		})
	}
}

func TestStopMuteReason(t *testing.T) {
	// A main session: first prompt typed by the user, later woken by a task
	// notification. Even the task-notification turn must alert.
	mainSession := writeTranscript(t,
		`{"type":"permission-mode","permissionMode":"default"}`,
		metaEntry("", "p1"),
		userPrompt("human", "p1", "fix the bug"),
		assistantEntry("on it"),
		toolResult("p1"),
		userPrompt("task_notification", "p2", "<task-notification>done</task-notification>"),
		assistantEntry("all done"),
	)

	// A Desktop child session: the brief is host_synthetic, then a human
	// follow-up, then a host-injected side-session event.
	childSession := writeTranscript(t,
		`{"type":"permission-mode","permissionMode":"plan"}`,
		metaEntry("", "c1"),
		userPromptBlocks("host_synthetic", "c1", childBrief),
		toolResult("c1"),
		assistantEntry("done with the brief"),
		userPrompt("human", "c2", "also update the docs"),
		toolResult("c2"),
		assistantEntry("docs updated"),
		userPrompt("host_synthetic", "c3", "<side-sessions-event>...</side-sessions-event>"),
		userPrompt("task_notification", "c4", "<task-notification>done</task-notification>"),
		userPrompt("", "c5", "entry without turnOrigin"),
		userPrompt("sdk", "c6", "<command-name>/code-review</command-name>"),
		userPrompt("some_future_origin", "c7", "unknown origin"),
	)

	// A child session whose transcript also contains broken lines and a
	// huge (> bufio default buffer) assistant line before the matching prompt.
	huge := assistantEntry(strings.Repeat("x", 300*1024))
	messyChild := writeTranscript(t,
		`not json at all`,
		userPrompt("host_synthetic", "m1", childBrief),
		huge,
		`{"type":"user", broken`,
		userPrompt("task_notification", "m2", "<task-notification/>"),
	)

	// A tool_result entry that shares the matching promptId must not be taken
	// for the prompt itself (it carries no turnOrigin).
	toolResultFirst := writeTranscript(t,
		userPrompt("host_synthetic", "t1", childBrief),
		toolResult("t2"),
		userPrompt("task_notification", "t2", "<task-notification/>"),
	)

	// Messages injected mid-turn. Automated ones keep the turn muted; one the
	// user may have typed (no origin, or an unknown kind) makes it alert.
	automatedQueued := writeTranscript(t,
		userPrompt("host_synthetic", "q1", childBrief),
		queuedCommand(nil, "typed during an earlier turn"),
		userPrompt("host_synthetic", "q2", "<side-sessions-event>...</side-sessions-event>"),
		queuedCommand(map[string]any{"kind": "task-notification"}, "<task-notification/>"),
		queuedCommand(map[string]any{"kind": "peer", "from": "a1"}, "<agent-message/>"),
		assistantEntry("done"),
	)
	userQueued := writeTranscript(t,
		userPrompt("host_synthetic", "u1", childBrief),
		queuedCommand(map[string]any{"kind": "task-notification"}, "<task-notification/>"),
		queuedCommand(nil, "also fix Y"),
		assistantEntry("done"),
	)
	unknownQueued := writeTranscript(t,
		userPrompt("host_synthetic", "k1", childBrief),
		queuedCommand(map[string]any{"kind": "some_future_kind"}, "?"),
	)
	// A user prompt that merely mentions queued_command is not an attachment.
	mentionQueued := writeTranscript(t,
		userPrompt("host_synthetic", "n1", childBrief),
		userPrompt("human", "n2", `what is "queued_command"?`),
		userPrompt("task_notification", "n3", "<task-notification/>"),
		toolResult("n3"),
	)

	running := json.RawMessage(`[{"id":"a","type":"subagent","status":"running"}]`)

	cases := []struct {
		name  string
		input hookInput
		want  string
	}{
		{"background task running beats everything", hookInput{BackgroundTasks: running, TranscriptPath: mainSession, PromptID: "p1"}, muteReasonBackgroundTasks},
		{"background tasks all completed", hookInput{BackgroundTasks: json.RawMessage(`[{"status":"completed"}]`), TranscriptPath: mainSession, PromptID: "p1"}, ""},

		{"main session human turn", hookInput{TranscriptPath: mainSession, PromptID: "p1"}, ""},
		{"main session task-notification turn", hookInput{TranscriptPath: mainSession, PromptID: "p2"}, ""},

		{"child session first (brief) turn", hookInput{TranscriptPath: childSession, PromptID: "c1"}, muteReasonChildSession},
		{"child session human turn", hookInput{TranscriptPath: childSession, PromptID: "c2"}, ""},
		{"child session host-injected event turn", hookInput{TranscriptPath: childSession, PromptID: "c3"}, muteReasonChildSession},
		{"child session task-notification turn", hookInput{TranscriptPath: childSession, PromptID: "c4"}, muteReasonChildSession},
		{"child session slash-command (sdk) turn", hookInput{TranscriptPath: childSession, PromptID: "c6"}, ""},

		{"messy child skips bad and huge lines", hookInput{TranscriptPath: messyChild, PromptID: "m2"}, muteReasonChildSession},
		{"tool_result sharing promptId is skipped", hookInput{TranscriptPath: toolResultFirst, PromptID: "t2"}, muteReasonChildSession},

		{"automated mid-turn messages stay muted", hookInput{TranscriptPath: automatedQueued, PromptID: "q2"}, muteReasonChildSession},
		{"user mid-turn message alerts", hookInput{TranscriptPath: userQueued, PromptID: "u1"}, ""},
		{"unknown mid-turn origin alerts", hookInput{TranscriptPath: unknownQueued, PromptID: "k1"}, ""},
		{"queued_command text in a prompt is ignored", hookInput{TranscriptPath: mentionQueued, PromptID: "n3"}, muteReasonChildSession},

		// Fail open.
		{"turnOrigin missing on matching prompt", hookInput{TranscriptPath: childSession, PromptID: "c5"}, ""},
		{"unknown turnOrigin on matching prompt", hookInput{TranscriptPath: childSession, PromptID: "c7"}, ""},
		{"no matching prompt", hookInput{TranscriptPath: childSession, PromptID: "nope"}, ""},
		{"prompt_id missing", hookInput{TranscriptPath: childSession}, ""},
		{"transcript_path missing", hookInput{PromptID: "c4"}, ""},
		{"transcript unreadable", hookInput{TranscriptPath: filepath.Join(t.TempDir(), "missing.jsonl"), PromptID: "c4"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stopMuteReason(c.input); got != c.want {
				t.Errorf("stopMuteReason() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestStopMuteReasonSessionPending(t *testing.T) {
	// A main session (first prompt typed by the user) driving a chain of
	// child sessions: each report wakes it as a host_synthetic turn.
	mainStart := []string{
		`{"type":"permission-mode","permissionMode":"default"}`,
		userPrompt("human", "h1", "/pr-review-loop"),
		startSessionUse("toolu_h1", true),
		toolResultFor("h1", "toolu_h1", startedText, false),
		assistantEntry("I'll report back when round 1 ends."),
	}
	transcript := func(turn ...string) string {
		return writeTranscript(t, append(append([]string{}, mainStart...), turn...)...)
	}
	woken := userPromptBlocks("host_synthetic", "w1", `<system-reminder>The session "Round 1" you started ended its turn.</system-reminder>`)

	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"woken turn starts a waking session", []string{
			woken,
			assistantEntry("round 1 found 2 issues, fixed"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
			assistantEntry("Round 2 started."),
		}, muteReasonSessionPending},
		{"task-notification turn starts a waking session", []string{
			userPrompt("task_notification", "w1", "<task-notification/>"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, muteReasonSessionPending},
		{"one of several start_session calls succeeds", []string{
			woken,
			startSessionUse("toolu_a", true),
			toolResultFor("w1", "toolu_a", "Error: the app refused", true),
			startSessionUse("toolu_b", true),
			toolResultFor("w1", "toolu_b", startedText, false),
		}, muteReasonSessionPending},
		{"automated mid-turn messages keep it muted", []string{
			woken,
			queuedCommand(map[string]any{"kind": "task-notification"}, "<task-notification/>"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
			queuedCommand(map[string]any{"kind": "peer", "from": "a1"}, "<agent-message/>"),
		}, muteReasonSessionPending},
		{"bare start_session tool name, explicit local target", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"start_session","input":{"initiation":"user_asked","target":"local","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, muteReasonSessionPending},
		{"plain string tool_result content", []string{
			woken,
			startSessionUse("toolu_w1", true),
			`{"type":"user","promptId":"w1","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_w1","content":"Started session \"Round 2\" (session_id: local_1)."}]}}`,
		}, muteReasonSessionPending},

		// Must alert.
		{"final summary turn starts nothing", []string{
			woken,
			assistantEntry("All 3 rounds done. Merge the PR?"),
		}, ""},
		{"relaying a child session's question", []string{
			woken,
			assistantEntry("Round 2 asks: should X be kept?"),
		}, ""},
		{"own_initiative card instead of a start", []string{
			woken,
			startSessionUse("toolu_w1", nil),
			toolResultFor("w1", "toolu_w1", "Proposed a task card (task_id: task_ab12). The user can start it.", false),
		}, ""},
		{"wake_when_done false", []string{
			woken,
			startSessionUse("toolu_w1", false),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"wake_when_done mistyped", []string{
			woken,
			startSessionUse("toolu_w1", "true"),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"start_session result is an error", []string{
			woken,
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, true),
		}, ""},
		{"start_session result is not Started session", []string{
			woken,
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", "Not started: the app caps how many sessions run at once.", false),
		}, ""},
		{"start_session interrupted before its result", []string{
			woken,
			startSessionUse("toolu_w1", true),
		}, ""},
		{"result for another tool_use id", []string{
			woken,
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_other", startedText, false),
		}, ""},
		{"other tool whose name lacks start_session", []string{
			woken,
			toolUseLine("assistant", "toolu_w1", "mcp__ccd_session__send_message", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"tool name only ends in start_session", []string{
			woken,
			toolUseLine("assistant", "toolu_w1", "mcp__foo__restart_session", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"cloud start never wakes the parent", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"mcp__ccd_session__start_session","input":{"initiation":"user_asked","target":"cloud","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"start in another folder may never wake the parent", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"mcp__ccd_session__start_session","input":{"initiation":"user_asked","cwd":"~/other-repo","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"start on an SSH host", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"mcp__ccd_session__start_session","input":{"initiation":"user_asked","target":"ssh","host":"devbox","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"start from a saved environment", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"mcp__ccd_session__start_session","input":{"initiation":"user_asked","preset":"staging","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"unknown target", []string{
			woken,
			`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_w1","name":"mcp__ccd_session__start_session","input":{"initiation":"user_asked","target":"some_future_target","wake_when_done":true}}]}}`,
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"tool_use only in an api-request-blob entry", []string{
			woken,
			toolUseLine("api-request-blob", "toolu_w1", "mcp__ccd_session__start_session", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"user typed mid-turn", []string{
			woken,
			queuedCommand(nil, "wait, stop after this round"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"user typed after the start", []string{
			woken,
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
			queuedCommand(nil, "also check the docs"),
		}, ""},
		{"human turn starts a waking session", []string{
			userPrompt("human", "w1", "run two more rounds"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
		{"sdk turn starts a waking session", []string{
			userPrompt("sdk", "w1", "<command-name>/pr-review-loop</command-name>"),
			startSessionUse("toolu_w1", true),
			toolResultFor("w1", "toolu_w1", startedText, false),
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := transcript(c.lines...)
			if got := stopMuteReason(hookInput{TranscriptPath: p, PromptID: "w1"}); got != c.want {
				t.Errorf("stopMuteReason() = %q, want %q", got, c.want)
			}
		})
	}

	t.Run("start in an earlier turn doesn't count", func(t *testing.T) {
		// Turn h1 (human) started a waking session; turn w1 starts nothing.
		p := transcript(woken, assistantEntry("All done."))
		if got := stopMuteReason(hookInput{TranscriptPath: p, PromptID: "w1"}); got != "" {
			t.Errorf("stopMuteReason() = %q, want \"\"", got)
		}
	})

	t.Run("child session reports child_session", func(t *testing.T) {
		p := writeTranscript(t,
			userPrompt("host_synthetic", "c1", childBrief),
			userPrompt("host_synthetic", "c2", "<side-sessions-event>...</side-sessions-event>"),
			startSessionUse("toolu_c2", true),
			toolResultFor("c2", "toolu_c2", startedText, false),
		)
		if got := stopMuteReason(hookInput{TranscriptPath: p, PromptID: "c2"}); got != muteReasonChildSession {
			t.Errorf("stopMuteReason() = %q, want %q", got, muteReasonChildSession)
		}
	})
}

func TestStopMuteReasonFirstPromptMissingOrigin(t *testing.T) {
	// A transcript whose first real prompt lacks turnOrigin (older Claude Code)
	// is treated as a main session.
	p := writeTranscript(t,
		userPrompt("", "x1", "hello"),
		userPrompt("task_notification", "x2", "<task-notification/>"),
	)
	if got := stopMuteReason(hookInput{TranscriptPath: p, PromptID: "x2"}); got != "" {
		t.Errorf("stopMuteReason() = %q, want \"\"", got)
	}
}

func TestRunStopMuteDebugLog(t *testing.T) {
	// End-to-end through Run with debug on and both outputs off: nothing is
	// spoken, and the log carries the mute reason.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".cvox.json"), []byte(`{"debug":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	transcript := writeTranscript(t,
		userPrompt("host_synthetic", "c1", childBrief),
		userPrompt("task_notification", "c2", "<task-notification/>"),
	)
	mainTranscript := writeTranscript(t,
		userPrompt("human", "h1", "/pr-review-loop"),
		userPrompt("host_synthetic", "h2", "<system-reminder>round 1 ended</system-reminder>"),
		startSessionUse("toolu_h2", true),
		toolResultFor("h2", "toolu_h2", startedText, false),
	)

	payload := func(fields map[string]any) string {
		fields["hook_event_name"] = "Stop"
		fields["cwd"] = proj
		b, _ := json.Marshal(fields)
		return string(b)
	}
	payloads := []string{
		payload(map[string]any{"background_tasks": []any{map[string]any{"type": "subagent", "status": "running"}}}),
		// A wrongly typed field must not drop the event: it is still logged.
		payload(map[string]any{"prompt_id": 42}),
		payload(map[string]any{"transcript_path": transcript, "prompt_id": "c2", "background_tasks": []any{}}),
		payload(map[string]any{"transcript_path": transcript, "prompt_id": "missing"}),
		payload(map[string]any{"transcript_path": mainTranscript, "prompt_id": "h2"}),
	}
	for _, p := range payloads {
		if err := Run(strings.NewReader(p), proj, false); err != nil {
			t.Fatalf("Run: %v", err)
		}
	}

	content, err := os.ReadFile(filepath.Join(proj, ".cvox.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 log lines, got %d: %q", len(lines), content)
	}
	if !strings.HasSuffix(lines[0], " muted=background_tasks") {
		t.Errorf("line 1 = %q, want muted=background_tasks", lines[0])
	}
	if !strings.Contains(lines[1], "Stop tool= cwd=") || strings.Contains(lines[1], "muted=") {
		t.Errorf("line 2 = %q, want an unmuted Stop line for the mistyped prompt_id", lines[1])
	}
	if !strings.HasSuffix(lines[2], " muted=child_session") {
		t.Errorf("line 3 = %q, want muted=child_session", lines[2])
	}
	if strings.Contains(lines[3], "muted=") {
		t.Errorf("line 4 = %q, want no mute reason", lines[3])
	}
	if !strings.HasSuffix(lines[4], " muted=session_pending") {
		t.Errorf("line 5 = %q, want muted=session_pending", lines[4])
	}
}

// BenchmarkTurnScan measures worst-case scans of a ~6 MB transcript with no
// matching prompt, so every line is read: a child session and a main session
// (which, since the session_pending rule, also scans to the end).
func BenchmarkTurnScan(b *testing.B) {
	for _, first := range []string{"host_synthetic", "human"} {
		b.Run(first, func(b *testing.B) {
			lines := []string{userPrompt(first, "c1", childBrief)}
			for i := 0; i < 1200; i++ {
				switch i % 6 {
				case 0:
					lines = append(lines, toolResult("c1"))
				case 1:
					lines = append(lines, assistantEntry(strings.Repeat("y", 20*1024)))
				default:
					lines = append(lines, assistantEntry(strings.Repeat("z", 2*1024)))
				}
			}
			lines = append(lines, assistantEntry(strings.Repeat("x", 225*1024)))
			p := filepath.Join(b.TempDir(), "big.jsonl")
			if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				scanTurn(p, "nomatch")
			}
		})
	}
}
