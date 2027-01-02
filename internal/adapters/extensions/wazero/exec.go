package wazero

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type execRequest struct {
	Argv           *[]string `json:"argv"`
	Cwd            *string   `json:"cwd"`
	Stdin          *string   `json:"stdin"`
	TimeoutSeconds *int      `json:"timeout_seconds"`
	MaxOutputBytes *int      `json:"max_output_bytes"`
}

func (d *doorCall) exec(ctx context.Context, data []byte) doorAnswer {
	var req execRequest
	if err := strict(data, &req); err != nil {
		return badRequest(err)
	}
	if req.Argv != nil {
		d.asked = *req.Argv
	}
	if req.Argv == nil || len(*req.Argv) == 0 || (*req.Argv)[0] == "" {
		return refused(domain.DoorBadRequest, "argv needs at least the program's name")
	}
	for _, a := range *req.Argv {
		if strings.ContainsRune(a, 0) {
			return refused(domain.DoorBadRequest, "an argv entry holds a NUL byte")
		}
	}
	x := domain.DoorExec{Entry: d.ext.Name, Argv: *req.Argv, Dir: "."}
	if req.Cwd != nil {
		x.Dir = filepath.Clean(*req.Cwd)
		if x.Dir != "." && !filepath.IsLocal(x.Dir) {
			return refused(domain.DoorBadRequest, "cwd %q must stay inside the session root", *req.Cwd)
		}
		real, err := filepath.EvalSymlinks(filepath.Join(d.scope.Root, x.Dir))
		if err != nil {
			return refused(domain.DoorBadRequest, "cwd %q isn't a folder Zest can reach", *req.Cwd)
		}
		inside, err := filepath.Rel(d.realRoot, real)
		if err != nil || (inside != "." && !filepath.IsLocal(inside)) {
			return refused(domain.DoorBadRequest, "cwd %q leads outside the session root", *req.Cwd)
		}
		x.Dir = inside
	}
	if req.Stdin != nil {
		x.Stdin = *req.Stdin
	}
	var problem *domain.DoorError
	if x.MaxOutputBytes, problem = domain.DoorExecOutput(req.MaxOutputBytes); problem != nil {
		return doorAnswer{err: problem}
	}
	if x.Timeout, problem = domain.DoorTimeout(req.TimeoutSeconds, d.timer.Remaining()); problem != nil {
		return doorAnswer{err: problem}
	}
	use := domain.DoorUse{Door: permission.DoorExec, Argv: x.Argv, Dir: x.Dir, Stdin: x.Stdin}
	if closed := d.request.Closed(permission.DoorExec); closed != nil {
		return d.refusal(ctx, use, closed)
	}
	if over := d.request.Operation(); over != nil {
		return doorAnswer{err: &over.Problem}
	}
	d.timer.Pause()
	res, err := d.keeper.Exec(ctx, d.scope, x)
	d.timer.Resume(commandTime(res, x.Timeout))
	if err != nil {
		d.keepFatal(err)
		return refused(domain.DoorFailed, "the command couldn't be run or recorded")
	}
	if res.Refused != nil {
		return doorAnswer{err: res.Refused}
	}
	return doorAnswer{ok: map[string]any{
		"exit_code": res.ExitCode, "stdout": res.Stdout, "stderr": res.Stderr,
		"stdout_omitted_bytes": res.StdoutOmitted, "stderr_omitted_bytes": res.StderrOmitted,
		"duration_ms": res.Duration.Milliseconds(),
	}}
}

func commandTime(res domain.DoorExecResult, timeout time.Duration) time.Duration {
	if res.Refused != nil && res.Refused.Code == domain.DoorTimedOut {
		return max(res.Duration, timeout)
	}
	return res.Duration
}
