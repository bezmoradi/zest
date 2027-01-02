package clipboard

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/bezmoradi/zest/internal/core/agent/ports"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	readTimeout  = 10 * time.Second
	maxNoteRunes = 300
	pngClass     = "PNG" + "f"
)

var errNoImage = errors.New("the clipboard holds no image")

const windowsScript = `Add-Type -AssemblyName System.Windows.Forms,System.Drawing; ` +
	`$i = [System.Windows.Forms.Clipboard]::GetImage(); ` +
	`if ($i -eq $null) { exit 3 }; ` +
	`$s = New-Object System.IO.MemoryStream; ` +
	`$i.Save($s, [System.Drawing.Imaging.ImageFormat]::Png); ` +
	`[Convert]::ToBase64String($s.ToArray())`

var imageTypes = []string{conversation.MediaPNG, conversation.MediaJPEG, conversation.MediaGIF, conversation.MediaWebP}

type Config struct {
	GOOS     string
	Env      func() []string
	Getenv   func(string) string
	LookPath func(string) (string, error)
}

type Reader struct {
	cfg Config
}

var _ ports.Clipboard = (*Reader)(nil)

func New(cfg Config) *Reader {
	return &Reader{cfg: cfg}
}

func (r *Reader) ReadImage(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	switch {
	case r.cfg.GOOS == "darwin":
		return r.macOS(ctx)
	case r.cfg.GOOS != "linux":
		return nil, fmt.Errorf("reading an image from the clipboard isn't supported on %s", r.cfg.GOOS)
	case r.cfg.Getenv("WSL_DISTRO_NAME") != "" || r.cfg.Getenv("WSL_INTEROP") != "":
		return r.windows(ctx)
	case r.cfg.Getenv("WAYLAND_DISPLAY") != "":
		return r.listed(ctx, "wl-paste", "the wl-clipboard package", []string{"--list-types"}, func(t string) []string { return []string{"--no-newline", "--type", t} })
	case r.cfg.Getenv("DISPLAY") != "":
		return r.listed(ctx, "xclip", "the xclip package", []string{"-selection", "clipboard", "-target", "TARGETS", "-out"}, func(t string) []string { return []string{"-selection", "clipboard", "-target", t, "-out"} })
	}
	return nil, errors.New("reading an image from the clipboard needs wl-paste (Wayland) or xclip (X11), and neither WAYLAND_DISPLAY nor DISPLAY is set")
}

func (r *Reader) macOS(ctx context.Context) ([]byte, error) {
	out, stderr, err := r.run(ctx, "osascript", "macOS's osascript", "-e", "the clipboard as «class "+pngClass+"»")
	if err != nil {
		if strings.Contains(stderr, "-1700") {
			return nil, errNoImage
		}
		return nil, err
	}
	text := strings.TrimSpace(string(out))
	text, ok := strings.CutPrefix(text, "«data "+pngClass)
	if !ok || !strings.HasSuffix(text, "»") {
		return nil, errNoImage
	}
	data, err := hex.DecodeString(strings.TrimSuffix(text, "»"))
	if err != nil {
		return nil, fmt.Errorf("osascript gave clipboard data Zest can't read: %w", err)
	}
	return data, nil
}

func (r *Reader) windows(ctx context.Context) ([]byte, error) {
	out, _, err := r.run(ctx, "powershell.exe", "Windows PowerShell (powershell.exe)", "-NoProfile", "-NonInteractive", "-Command", windowsScript)
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 3 {
		return nil, errNoImage
	}
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return nil, fmt.Errorf("powershell.exe gave clipboard data Zest can't read: %w", err)
	}
	return data, nil
}

func (r *Reader) listed(ctx context.Context, tool, from string, list []string, get func(string) []string) ([]byte, error) {
	out, note, err := r.run(ctx, tool, tool+" from "+from, list...)
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return nil, fmt.Errorf("%w (%s: %s)", errNoImage, tool, note)
	}
	if err != nil {
		return nil, err
	}
	offered := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		offered[strings.TrimSpace(line)] = true
	}
	for _, t := range imageTypes {
		if offered[t] {
			data, _, err := r.run(ctx, tool, tool+" from "+from, get(t)...)
			return data, err
		}
	}
	return nil, errNoImage
}

func (r *Reader) run(ctx context.Context, tool, from string, args ...string) ([]byte, string, error) {
	path, err := r.cfg.LookPath(tool)
	if err != nil {
		return nil, "", fmt.Errorf("reading an image from the clipboard needs %s, which isn't on PATH", from)
	}
	var stdout limited
	var stderr bytes.Buffer
	stdout.max = 2*conversation.MaxImageFileBytes + 64
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = r.cfg.Env()
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	note := clean(stderr.String())
	switch {
	case stdout.over:
		return nil, note, fmt.Errorf("the clipboard's image is larger than the %d MiB Zest reads", conversation.MaxImageFileBytes>>20)
	case ctx.Err() != nil:
		return nil, note, fmt.Errorf("%s didn't answer within %s", tool, readTimeout)
	case err != nil && note != "":
		return nil, note, fmt.Errorf("%s failed: %s: %w", tool, note, err)
	case err != nil:
		return nil, note, fmt.Errorf("%s failed: %w", tool, err)
	}
	return stdout.buf.Bytes(), note, nil
}

type limited struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		l.over = true
		return 0, io.ErrShortWrite
	}
	return l.buf.Write(p)
}

func clean(s string) string {
	runes := []rune(strings.Join(strings.Fields(strings.ToValidUTF8(s, "?")), " "))
	if len(runes) > maxNoteRunes {
		return string(runes[:maxNoteRunes]) + "..."
	}
	return string(runes)
}
