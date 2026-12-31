package ui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// Regression tests for "f (quick fork) does nothing on remote sessions".
//
// The f-key dispatch in handleMainKey only forked ItemTypeSession rows, so
// pressing f on a remote-session row was a silent no-op. These tests pin the
// remote fork path at the same dispatch boundary used by the remote move and
// remote group-create tests: the key must return the SSH-routed cmd, guard
// against a duplicate fork while one is in flight, and refresh the fleet
// list once the remote confirms. The SSH arguments themselves are covered by
// TestSSHRunnerForkSession_* in the session package.

func armHomeWithOneRemoteSessionForFork(t *testing.T) *Home {
	t.Helper()

	withTempAgentDeckHome(t, `
[remotes.lab]
host = "alice@lab.example"
agent_deck_path = "/usr/local/bin/agent-deck"
`)

	home := NewHome()
	home.width = 120
	home.height = 40
	home.initialLoading = false
	home.remoteSessions = map[string][]session.RemoteSessionInfo{
		"lab": {{ID: "remote-id-xyz", Title: "remote session", Group: "work", Tool: "claude"}},
	}
	home.flatItems = []session.Item{
		{
			Type:       session.ItemTypeRemoteSession,
			RemoteName: "lab",
			RemoteSession: &session.RemoteSessionInfo{
				ID:    "remote-id-xyz",
				Title: "remote session",
				Group: "work",
				Tool:  "claude",
			},
		},
	}
	home.cursor = 0
	return home
}

// TestRemoteFork_FKeyReturnsForkCmd pins the dispatch: f on a remote-session
// row must return the SSH-routed fork cmd, mark the row as forking, and must
// not touch the local instance list.
func TestRemoteFork_FKeyReturnsForkCmd(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)

	model, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	if cmd == nil {
		t.Fatal("f on a remote session returned a nil cmd; expected the SSH-routed fork")
	}
	if _, ok := model.(*Home); !ok {
		t.Fatalf("unexpected model type %T", model)
	}
	forkID := remoteRestartAnimationID("lab", "remote-id-xyz")
	if _, forking := home.remoteForking[forkID]; !forking {
		t.Fatal("remote row was not marked as forking (in-flight guard)")
	}
	if _, animated := home.forkingSessions[forkID]; !animated {
		t.Fatal("remote row was not marked as forking (animation)")
	}
	if len(home.instances) != 0 {
		t.Fatalf("local instances mutated by remote fork: %d rows", len(home.instances))
	}
	if home.forkDialog.IsVisible() {
		t.Fatal("quick fork on a remote session must not open the fork dialog")
	}
}

// TestRemoteFork_SecondFIsRefusedWhileInFlight pins the duplicate guard: a
// second f while the remote has not answered yet must not issue another fork.
func TestRemoteFork_SecondFIsRefusedWhileInFlight(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)

	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd == nil {
		t.Fatal("first f returned a nil cmd")
	}
	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd != nil {
		t.Fatal("second f while forking returned a cmd; expected the in-flight guard to refuse it")
	}
	if home.err == nil {
		t.Fatal("second f while forking did not explain why it was refused")
	}
}

// TestRemoteFork_ForkedMsgRefreshesFleet pins the confirmation path: once the
// remote reports the fork, the in-flight guard clears and the remote session
// list is fetched again so the new row appears.
func TestRemoteFork_ForkedMsgRefreshesFleet(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)
	forkID := remoteRestartAnimationID("lab", "remote-id-xyz")
	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd == nil {
		t.Fatal("f returned a nil cmd")
	}

	model, cmd := home.Update(remoteSessionForkedMsg{remoteName: "lab", sessionID: "remote-id-xyz", title: "remote session", newID: "child-1"})
	h, ok := model.(*Home)
	if !ok {
		t.Fatalf("unexpected model type %T", model)
	}
	if cmd == nil {
		t.Fatal("successful remote fork returned a nil cmd; expected a remote session refresh")
	}
	if _, forking := h.remoteForking[forkID]; forking {
		t.Fatal("in-flight guard not cleared after the remote confirmed the fork")
	}
	if _, animated := h.forkingSessions[forkID]; animated {
		t.Fatal("fork animation not cleared after the remote confirmed the fork")
	}

	// A second f must be accepted again now that the first fork finished.
	if _, cmd := h.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd == nil {
		t.Fatal("f after a finished fork returned a nil cmd")
	}
}

// TestRemoteFork_ForkedMsgErrorClearsGuard pins the failure path: the error
// is shown, the guard clears, and no refresh is issued for a fork that never
// happened.
func TestRemoteFork_ForkedMsgErrorClearsGuard(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)
	forkID := remoteRestartAnimationID("lab", "remote-id-xyz")
	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd == nil {
		t.Fatal("f returned a nil cmd")
	}

	model, cmd := home.Update(remoteSessionForkedMsg{remoteName: "lab", sessionID: "remote-id-xyz", title: "remote session", err: errors.New("not a forkable session (tool: gemini)")})
	h := model.(*Home)
	if cmd != nil {
		t.Fatal("failed remote fork returned a cmd; expected no refresh")
	}
	if _, forking := h.remoteForking[forkID]; forking {
		t.Fatal("in-flight guard not cleared after the remote refused the fork")
	}
	if _, animated := h.forkingSessions[forkID]; animated {
		t.Fatal("fork animation not cleared after the remote refused the fork")
	}
	if h.err == nil {
		t.Fatal("remote fork failure was not surfaced")
	}
}

func TestRemoteFork_ShiftFUsesRemoteOptionsAndOriginalSource(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)
	calls, _ := installFakeSSHForRemoteSendTest(t, "lab", `#!/bin/sh
echo "$*" >> "$FAKE_SSH_CALLS"
case "$*" in
  *--preview*) echo '{"id":"remote-id-xyz","title":"remote session","group":"work","worktree_capable":true,"worktree":true,"branch":"exp/task","branches":["exp/task-two"],"sandbox":true,"chrome":true,"conductors":[{"id":"lead","title":"Lead"}],"parent":"lead"}' ;;
  *) echo '{"new_id":"child-1"}' ;;
esac
`)
	home.insertModeRemoteName, home.insertModeRemoteID = "lab", "remote-id-xyz"
	_, load := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
	if load == nil || !home.forkDialog.IsVisible() {
		t.Fatalf("expected remote fork dialog to load: %v", home.err)
	}
	home.flatItems = nil // a fleet refresh must not retarget the fork
	home.Update(load())
	d := home.forkDialog
	name, group, branch, wt := d.GetValuesWithWorktree()
	if name != "remote session (fork)" || group != "work" || branch != "exp/task" || !wt ||
		!d.IsSandboxEnabled() || !d.GetOptions().UseChrome || d.GetParentSessionID() != "lead" {
		t.Fatalf("remote defaults missing: %v\n%s", home.err, d.View())
	}
	d.setFocus(forkFocusBranch)
	home.handleForkDialogKey(tea.KeyMsg{Type: tea.KeyCtrlF})
	if !d.IsBranchPickerOpen() {
		t.Fatal("missing remote branch picker")
	}
	home.handleForkDialogKey(tea.KeyMsg{Type: tea.KeyEnter})
	d.nameInput.SetValue("my fork")
	d.groupInput.SetValue("team/demo")
	d.ToggleWithState()
	d.ToggleWithStateAndGitignored()
	_, submit := home.handleForkDialogKey(tea.KeyMsg{Type: tea.KeyEnter})
	if submit == nil || d.IsVisible() {
		t.Fatalf("submit failed: %v / %s", home.err, d.validationErr)
	}
	result := submit().(remoteSessionForkedMsg)
	if result.err != nil || result.newID != "child-1" || result.sessionID != "remote-id-xyz" || len(home.instances) != 0 {
		t.Fatalf("wrong fork result: %+v", result)
	}
	data, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"--source-id=remote-id-xyz", "--title=my fork", "--group=team/demo", "--worktree=exp/task-two",
		"--new-branch", "--no-branch-prefix", "--with-state-and-gitignored", "--sandbox", "--parent=lead",
		"--chrome=true", "--skip-permissions=false", "--auto-mode=false", "--teammate-mode=false",
	} {
		if !strings.Contains(string(data), part) {
			t.Errorf("missing %q in %s", part, data)
		}
	}
}

func TestRemoteFork_CancelDuringLoadIgnoresLateReply(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)
	installFakeSSHForRemoteSendTest(t, "lab", "#!/bin/sh\necho '{\"id\":\"remote-id-xyz\",\"title\":\"old\"}'\n")
	key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}}
	_, load := home.handleMainKey(key)
	if load == nil {
		t.Fatal("no preview command")
	}
	if _, cmd := home.handleForkDialogKey(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("submitted before defaults arrived")
	}
	home.handleForkDialogKey(tea.KeyMsg{Type: tea.KeyEsc})
	home.Update(load())
	if home.forkDialog.IsVisible() || len(home.remoteForking) != 0 {
		t.Fatal("late preview reopened canceled dialog or started a fork")
	}
	home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}})
	if _, cmd := home.handleMainKey(key); cmd != nil || home.err == nil {
		t.Fatal("F allowed a duplicate fork")
	}
}

func TestRemoteFork_RefusesBadPreviewWithoutForking(t *testing.T) {
	for _, reply := range []string{
		`{"id":"different"}`,
		`{"id":"remote-id-xyz","conductors":[{"id":"a\u001bb"}]}`,
		`flag provided but not defined: -preview`,
	} {
		home := armHomeWithOneRemoteSessionForFork(t)
		calls, _ := installFakeSSHForRemoteSendTest(t, "lab", `#!/bin/sh
echo "$*" >> "$FAKE_SSH_CALLS"
printf '%s\n' "$FAKE_PREVIEW"
`)
		t.Setenv("FAKE_PREVIEW", reply)
		_, load := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
		if load == nil {
			t.Fatal("no preview command")
		}
		home.Update(load())
		data, err := os.ReadFile(calls)
		if err != nil || strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "--preview") ||
			home.forkDialog.IsVisible() || home.err == nil || len(home.remoteForking) != 0 {
			t.Fatalf("bad preview %q: %s / %v / %v", reply, data, err, home.err)
		}
	}
}

// TestRemoteFork_GuardOutlivesAnimationCleanup pins the P1 from review: the
// in-flight guard must not live in forkingSessions alone, because
// cleanupExpiredAnimations drops every key absent from instanceByID on the
// next tick and remote keys are never there. A slow SSH fork that outlives
// the animation must still refuse a second f.
func TestRemoteFork_GuardOutlivesAnimationCleanup(t *testing.T) {
	home := armHomeWithOneRemoteSessionForFork(t)
	forkID := remoteRestartAnimationID("lab", "remote-id-xyz")
	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd == nil {
		t.Fatal("first f returned a nil cmd")
	}

	// Model the 2-second tick running while SSH is still in flight.
	home.forkingSessions[forkID] = time.Now().Add(-time.Minute)
	home.cleanupExpiredAnimations(home.forkingSessions, 20*time.Second, 5*time.Second)
	if _, animated := home.forkingSessions[forkID]; animated {
		t.Fatal("expired remote fork animation was not cleaned up")
	}
	if _, inFlight := home.remoteForking[forkID]; !inFlight {
		t.Fatal("animation cleanup released the in-flight remote fork guard")
	}

	if _, cmd := home.handleMainKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'f'}}); cmd != nil {
		t.Fatal("second f after animation cleanup started a duplicate remote fork")
	}
	if home.err == nil {
		t.Fatal("second f after animation cleanup did not explain why it was refused")
	}

	// The remote's answer (success or error) is the only thing that clears it.
	home.Update(remoteSessionForkedMsg{remoteName: "lab", sessionID: "remote-id-xyz", title: "remote session", newID: "child-1"})
	if _, inFlight := home.remoteForking[forkID]; inFlight {
		t.Fatal("remoteSessionForkedMsg did not clear the in-flight guard")
	}
}
