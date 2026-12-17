package container

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

type Flavor int

const (
	FlavorDocker Flavor = iota + 1
	FlavorPodman
)

func (f Flavor) String() string {
	if f == FlavorPodman {
		return "Podman"
	}
	return "Docker"
}

type Runtime struct {
	Path     string
	Flavor   Flavor
	Version  string
	Rootless bool
	env      []string
}

const (
	dockerInfo      = `{{.ServerVersion}}|{{json .SecurityOptions}}`
	podmanInfo      = `{{.Version.Version}}|{{.Host.Security.Rootless}}`
	infoTimeout     = 30 * time.Second
	controlTimeout  = 30 * time.Second
	maxMessageBytes = 400
)

var runtimeNames = []string{"docker", "podman"}

var errTimedOut = errors.New("timed out")

func detect(ctx context.Context, root string, env []string) (Runtime, error) {
	names := runtimeNames
	var problems []string
	for _, name := range names {
		found, err := exec.LookPath(name)
		if errors.Is(err, exec.ErrNotFound) {
			continue
		}
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		path, err := resolveProgram(found, root)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		rt, err := identify(ctx, name, path, env)
		if err != nil && ctx.Err() != nil {
			return Runtime{}, err
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s doesn't work: %v", name, err))
			continue
		}
		return rt, nil
	}
	if len(problems) == 0 {
		return Runtime{}, fmt.Errorf("neither %s is on PATH", strings.Join(names, " nor "))
	}
	return Runtime{}, errors.New(strings.Join(problems, "; "))
}

func resolveProgram(found, root string) (string, error) {
	abs, err := filepath.Abs(found)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", found, err)
	}
	path, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", abs, err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("check the session root: %w", err)
	}
	for _, p := range []string{abs, path} {
		if within(root, p) || ancestorIs(p, rootInfo) {
			return "", fmt.Errorf("refusing %s: it is inside the session root %s, so the project could supply it", p, root)
		}
	}
	return abs, nil
}

func identify(ctx context.Context, name, path string, env []string) (Runtime, error) {
	order := []Flavor{FlavorDocker, FlavorPodman}
	if filepath.Base(name) == "podman" {
		order = []Flavor{FlavorPodman, FlavorDocker}
	}
	var first error
	for _, flavor := range order {
		rt := Runtime{Path: path, Flavor: flavor, env: env}
		format := dockerInfo
		if flavor == FlavorPodman {
			format = podmanInfo
		}
		out, err := rt.output(ctx, infoTimeout, "info", "--format", format)
		if err != nil {
			if first == nil {
				first = err
			}
			if errors.Is(err, errTimedOut) || ctx.Err() != nil {
				return Runtime{}, first
			}
			continue
		}
		version, extra, ok := strings.Cut(strings.TrimSpace(out), "|")
		if !ok || version == "" {
			if first == nil {
				first = fmt.Errorf("unexpected answer to info: %q", clean(out))
			}
			continue
		}
		rt.Version = clean(version)
		if flavor == FlavorPodman {
			rt.Rootless = strings.TrimSpace(extra) == "true"
		} else {
			rt.Rootless = strings.Contains(extra, "name=rootless")
		}
		return rt, nil
	}
	return Runtime{}, first
}

func (rt Runtime) String() string {
	mode := ""
	if rt.Rootless {
		mode = " rootless"
	}
	return fmt.Sprintf("%s %s%s", rt.Flavor, rt.Version, mode)
}

func (rt Runtime) output(parent context.Context, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, rt.Path, args...)
	cmd.Env = append([]string{}, rt.env...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		msg := clean(stderr.String())
		if msg == "" {
			msg = clean(stdout.String())
		}
		if parent.Err() != nil {
			return "", fmt.Errorf("%s %s was cancelled: %w", filepath.Base(rt.Path), args[0], parent.Err())
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%s %s didn't answer within %s: %w", filepath.Base(rt.Path), args[0], timeout, errTimedOut)
		}
		if msg == "" {
			return "", err
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}

func (rt Runtime) control(args ...string) error {
	_, err := rt.output(context.Background(), controlTimeout, args...)
	return err
}

func (rt Runtime) listed(name string, all bool) (bool, error) {
	args := []string{"ps", "--quiet", "--filter", "name=^" + name + "$"}
	if all {
		args = append(args, "--all")
	}
	out, err := rt.output(context.Background(), controlTimeout, args...)
	if err != nil {
		return false, fmt.Errorf("checking for container %s: %w", name, err)
	}
	return strings.TrimSpace(out) != "", nil
}

func (rt Runtime) projectContainers(ctx context.Context, root, group string) ([]string, error) {
	out, err := rt.output(ctx, infoTimeout, "ps", "--filter", "label="+LabelGroup+"="+group, "--filter", "volume="+root, "--format", "{{.Names}}")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

func clean(s string) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "?")
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			if !space {
				b.WriteString(" ")
			}
			space = true
			continue
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			b.WriteString("?")
		default:
			b.WriteRune(r)
		}
		space = false
		if b.Len() >= maxMessageBytes {
			b.WriteString("...")
			return b.String()
		}
	}
	return strings.TrimSpace(b.String())
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func hostUser() (int, int) {
	return os.Getuid(), os.Getgid()
}
