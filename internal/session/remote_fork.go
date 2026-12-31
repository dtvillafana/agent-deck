package session

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/asheshgoplani/agent-deck/internal/termtext"
)

// RemoteForkOptions contains only the editable choices. In particular, paths,
// environment and launch commands stay on the machine doing the fork.
type RemoteForkOptions struct {
	Title           string `json:"title"`
	Group           string `json:"group"`
	Parent          string `json:"parent,omitempty"`
	Worktree        bool   `json:"worktree"`
	Branch          string `json:"branch"`
	WithState       bool   `json:"with_state"`
	WithIgnored     bool   `json:"with_ignored"`
	Sandbox         bool   `json:"sandbox"`
	SkipPermissions bool   `json:"skip_permissions"`
	AutoMode        bool   `json:"auto_mode"`
	Chrome          bool   `json:"chrome"`
	TeammateMode    bool   `json:"teammate_mode"`
}

type ForkConductor struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type RemoteForkPreview struct {
	RemoteForkOptions
	ID              string          `json:"id"`
	WorktreeCapable bool            `json:"worktree_capable"`
	Branches        []string        `json:"branches"`
	Conductors      []ForkConductor `json:"conductors"`
}

func (r *SSHRunner) PreviewFork(ctx context.Context, id string) (RemoteForkPreview, error) {
	var p RemoteForkPreview
	out, err := r.Run(ctx, "session", "fork", "--json", "--preview", "--source-id="+id)
	if err != nil {
		return p, fmt.Errorf("loading fork options (requires a remote with session fork --preview): %w", err)
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return RemoteForkPreview{}, fmt.Errorf("parsing remote fork options: %w", err)
	}
	if p.ID != id || !ValidRemoteSessionID(p.ID) || (p.Parent != "" && !ValidRemoteSessionID(p.Parent)) {
		return RemoteForkPreview{}, fmt.Errorf("unexpected session ID in remote fork options")
	}
	p.Title = termtext.CleanField(p.Title)
	p.Group = termtext.CleanField(p.Group)
	p.Branch = termtext.CleanField(p.Branch)
	for i, name := range p.Branches {
		p.Branches[i] = termtext.CleanField(name)
	}
	for i, c := range p.Conductors {
		if err := checkRemoteID("conductor id", c.ID); err != nil {
			return RemoteForkPreview{}, err
		}
		p.Conductors[i].Title = termtext.CleanField(c.Title)
	}
	return p, nil
}

func (r *SSHRunner) ForkSessionWithOptions(ctx context.Context, id string, o RemoteForkOptions) (string, error) {
	args := []string{"session", "fork", "--json", "--source-id=" + id, "--title=" + o.Title, "--group=" + o.Group,
		"--skip-permissions=" + strconv.FormatBool(o.SkipPermissions), "--auto-mode=" + strconv.FormatBool(o.AutoMode),
		"--chrome=" + strconv.FormatBool(o.Chrome), "--teammate-mode=" + strconv.FormatBool(o.TeammateMode)}
	if o.Parent != "" {
		args = append(args, "--parent="+o.Parent)
	}
	if o.Worktree {
		// The dialog already suggested a [fork] prefix, or the user
		// selected an existing branch. Keep the displayed name verbatim.
		args = append(args, "--worktree="+o.Branch, "--new-branch", "--no-branch-prefix")
		if o.WithIgnored {
			args = append(args, "--with-state-and-gitignored")
		} else if o.WithState {
			args = append(args, "--with-state")
		}
	}
	if o.Sandbox {
		args = append(args, "--sandbox")
	}
	return parseRemoteFork(r.Run(ctx, args...))
}
