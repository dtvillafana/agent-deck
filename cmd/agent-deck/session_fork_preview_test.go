package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/asheshgoplani/agent-deck/internal/git"
	"github.com/asheshgoplani/agent-deck/internal/session"
)

func TestSessionForkPreviewAndSubmit(t *testing.T) {
	home := setupForkGroupResolveTest(t)
	repo := filepath.Join(home, "repo")
	initGitRepoForForkStateTest(t, repo)
	if err := os.WriteFile(filepath.Join(repo, "pending.txt"), []byte("uncommitted"), 0o600); err != nil {
		t.Fatal(err)
	}
	storage, instances, groups, err := loadSessionData(forkGroupResolveProfile)
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	source := instances[0]
	source.ProjectPath = repo
	lead := session.NewInstanceWithTool("lead", home, "claude")
	lead.IsConductor = true
	lead.Status = session.StatusRunning
	source.SetParentWithPath(lead.ID, home)
	instances = append(instances, lead)
	if err := storage.SaveWithGroups(instances, session.NewGroupTreeWithGroups(instances, groups)); err != nil {
		t.Fatal(err)
	}
	var child *session.Instance
	old := sessionForkBeforeStartHook
	sessionForkBeforeStartHook = func(_ *session.Instance, f *session.Instance, _ git.WorktreeStateOptions) { child = f }
	t.Cleanup(func() { sessionForkBeforeStartHook = old })
	output := captureStdout(t, func() {
		handleSessionFork(forkGroupResolveProfile, []string{"--preview", "--json", "--source-id=" + source.ID})
	})
	var preview struct {
		ID          string
		Parent      string
		Branch      string
		Branches    []string
		Worktree    bool
		WithState   bool `json:"with_state"`
		WithIgnored bool `json:"with_ignored"`
	}
	if err := json.Unmarshal([]byte(output), &preview); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	if child != nil || preview.ID != source.ID || preview.Parent != lead.ID || preview.Branch != "fork/worker" ||
		len(preview.Branches) == 0 || !preview.Worktree || !preview.WithState || preview.WithIgnored {
		t.Fatalf("unexpected preview: %s, child created: %t", output, child != nil)
	}
	handleSessionFork(forkGroupResolveProfile, []string{
		"--source-id=" + source.ID, "--parent=" + lead.ID, "--title=custom title", "--group=backend",
		"--worktree=" + preview.Branch, "--new-branch", "--no-branch-prefix", "--with-state",
		"--skip-permissions=false", "--auto-mode=true", "--chrome=true", "--teammate-mode=true",
	})
	if child == nil || child.Title != "custom title" || child.GroupPath != "platform/backend" || child.WorktreeBranch != preview.Branch ||
		child.ParentSessionID != lead.ID || child.ParentProjectPath != home || child.ForkedFrom != source.ID {
		t.Fatal("fork lost the selected title, group, conductor or origin")
	}
	if opts := child.GetClaudeOptions(); opts == nil || opts.SkipPermissions || !opts.AutoMode || !opts.UseChrome || !opts.UseTeammateMode {
		t.Fatalf("fork options lost: %+v", opts)
	}
	if data, err := os.ReadFile(filepath.Join(child.WorktreePath, "pending.txt")); err != nil || string(data) != "uncommitted" || child.WorktreePath == repo {
		t.Fatalf("working state missing from fork: %q, %v", data, err)
	}
	t.Logf("forked %q in %s on %s with %q", child.Title, child.GroupPath, child.WorktreeBranch, "pending.txt")
}
