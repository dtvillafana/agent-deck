package main

import (
	"strings"

	"github.com/asheshgoplani/agent-deck/internal/git"
	"github.com/asheshgoplani/agent-deck/internal/session"
)

func activeForkConductor(inst *session.Instance) bool {
	return inst != nil && inst.IsConductor && inst.Status != session.StatusError && inst.Status != session.StatusStopped
}

// Resolve the dialog on the owning host, without syncing a live agent,
// creating a worktree, or exposing the remote's full config.
func forkPreview(inst *session.Instance, instances []*session.Instance) session.RemoteForkPreview {
	cfg, _ := session.LoadUserConfig()
	var settings session.ForkSettings
	if cfg != nil {
		settings = cfg.Fork
	}
	plan := settings.Resolve(inst.IsSandboxed())
	opts := session.NewClaudeOptions(cfg)
	p := session.RemoteForkPreview{ID: inst.ID, RemoteForkOptions: session.RemoteForkOptions{
		Title: inst.Title, Group: inst.GroupPath, Sandbox: plan.Sandbox,
		SkipPermissions: opts.SkipPermissions, AutoMode: opts.AutoMode,
		Chrome: opts.UseChrome, TeammateMode: opts.UseTeammateMode,
	}}
	if backend, err := detectAndCreateBackend(inst.ProjectPath); err == nil {
		p.WorktreeCapable = true
		p.Worktree = plan.Worktree
		p.WithState = plan.Worktree && plan.WithState
		p.WithIgnored = p.WithState && plan.WithIgnored
		p.Branch = settings.GetBranchPrefix() + git.SanitizeBranchName(strings.ToLower(inst.Title))
		// Manual entry remains available when there are no Git refs.
		p.Branches, _ = git.ListBranchCandidates(backend.RepoDir())
	}
	suggested := inst.ParentSessionID
	if inst.IsConductor {
		suggested = inst.ID
	}
	for _, c := range instances {
		if activeForkConductor(c) {
			p.Conductors = append(p.Conductors, session.ForkConductor{ID: c.ID, Title: c.Title})
			if c.ID == suggested {
				p.Parent = c.ID
			}
		}
	}
	return p
}
