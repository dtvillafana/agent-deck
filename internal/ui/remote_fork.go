package ui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// Each opening gets its own target, independent of subsequent fleet refreshes.
type remoteForkTarget struct {
	name, id, title string
	loading         bool
	branches        []string
}

type remoteForkPreviewMsg struct {
	target  *remoteForkTarget
	preview session.RemoteForkPreview
	err     error
}

func (h *Home) openRemoteFork(name, id string) tea.Cmd {
	if _, busy := h.remoteForking[remoteRestartAnimationID(name, id)]; busy {
		h.setError(fmt.Errorf("remote session is forking, please wait..."))
		return nil
	}
	target := &remoteForkTarget{name: name, id: id, loading: true}
	h.forkDialog.SetSize(h.width, h.height)
	h.forkDialog.remote = target
	h.forkDialog.visible = true
	return func() tea.Msg {
		msg := remoteForkPreviewMsg{target: target}
		runner, err := remoteRunnerFor(name)
		if err != nil {
			msg.err = err
		} else {
			msg.preview, msg.err = runner.PreviewFork(context.Background(), id)
		}
		return msg
	}
}

func (h *Home) applyRemoteForkPreview(msg remoteForkPreviewMsg) {
	d := h.forkDialog
	if d.remote != msg.target {
		return // canceled, possibly reopened on the same source
	}
	if msg.err != nil {
		d.Hide()
		h.setError(fmt.Errorf("fork options on %s: %w", msg.target.name, msg.err))
		return
	}
	p := msg.preview
	d.resetFields(p.Title, p.Group)
	d.remote.loading = false
	d.remote.title = p.Title
	d.remote.branches = p.Branches
	d.branchInput.SetValue(p.Branch)
	d.worktreeCapable = p.WorktreeCapable
	d.worktreeEnabled = p.WorktreeCapable && p.Worktree
	d.withStateEnabled = d.worktreeEnabled && p.WithState
	d.withStateAndGitignored = d.withStateEnabled && p.WithIgnored
	d.sandboxEnabled = p.Sandbox
	d.optionsPanel.SetFromOptions(&session.ClaudeOptions{
		SkipPermissions: p.SkipPermissions, AutoMode: p.AutoMode,
		UseChrome: p.Chrome, UseTeammateMode: p.TeammateMode,
	})
	// Only the ID goes back. The owning host resolves the conductor's
	// current project path when building the launch command.
	for _, c := range p.Conductors {
		d.conductorSessions = append(d.conductorSessions, &session.Instance{ID: c.ID})
		d.conductorLabels = append(d.conductorLabels, conductorLabel{name: c.Title})
		if c.ID == p.Parent {
			d.conductorCursor = len(d.conductorSessions)
		}
	}
}
