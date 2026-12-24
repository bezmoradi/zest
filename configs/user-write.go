package configs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/pelletier/go-toml/v2/unstable"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	entryIndent = "  "
	lockWait    = 10 * time.Second
	lockPoll    = 50 * time.Millisecond
)

type arrayUpdate struct {
	key   string
	edit  func(old User, data []byte, blank bool) ([]byte, error)
	holds func(old, updated User) bool
}

func AddAllow(path string, entries []permission.Entry) (User, int, error) {
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return User{}, 0, fmt.Errorf("%s: %w", e, err)
		}
	}
	var added []permission.Entry
	user, err := updateArray(path, arrayUpdate{
		key: "allow",
		edit: func(old User, data []byte, blank bool) ([]byte, error) {
			list := old.Allowlist()
			for _, e := range entries {
				if !list.Has(e) && !slices.ContainsFunc(added, e.Equal) {
					added = append(added, e)
				}
			}
			return appendLines(data, blank, "allow", entryLines(added))
		},
		holds: func(old, updated User) bool {
			return slices.EqualFunc(updated.Allow, append(slices.Clone(old.Allow), added...), permission.Entry.Equal)
		},
	})
	if err != nil {
		return User{}, 0, err
	}
	return user, len(added), nil
}

func AddMCPTool(path string, entry permission.MCPAllowEntry) (User, permission.EffectKind, error) {
	if !ValidMCPToolName(entry.Tool) {
		return User{}, 0, fmt.Errorf("%s isn't an MCP tool name", Quote(entry.Tool))
	}
	if !ValidMCPFingerprint(entry.Fingerprint) {
		return User{}, 0, fmt.Errorf("%s isn't an MCP tool fingerprint", Quote(entry.Fingerprint))
	}
	return addToolEntry(path, toolList[permission.MCPAllowEntry]{key: "allow_mcp_tools", member: "fingerprint", entries: func(u User) []permission.MCPAllowEntry { return u.AllowMCPTools }, tool: func(e permission.MCPAllowEntry) string { return e.Tool }, digest: func(e permission.MCPAllowEntry) string { return e.Fingerprint }, line: mcpAllowLine}, entry)
}

func AddExtensionTool(path string, entry permission.ExtensionAllowEntry) (User, permission.EffectKind, error) {
	if !ValidExtensionToolName(entry.Tool) {
		return User{}, 0, fmt.Errorf("%s isn't an extension tool name", Quote(entry.Tool))
	}
	if !lowerHex(entry.SHA256, sha256HexDigits) {
		return User{}, 0, fmt.Errorf("%s isn't a module's SHA-256", Quote(entry.SHA256))
	}
	return addToolEntry(path, toolList[permission.ExtensionAllowEntry]{key: "allow_extension_tools", member: "sha256", entries: func(u User) []permission.ExtensionAllowEntry { return u.AllowExtensionTools }, tool: func(e permission.ExtensionAllowEntry) string { return e.Tool }, digest: func(e permission.ExtensionAllowEntry) string { return e.SHA256 }, line: extensionAllowLine}, entry)
}

type toolList[E comparable] struct {
	key     string
	member  string
	entries func(User) []E
	tool    func(E) string
	digest  func(E) string
	line    func(E) string
}

func addToolEntry[E comparable](path string, l toolList[E], entry E) (User, permission.EffectKind, error) {
	kind := permission.EffectAllowlistHad
	index := -1
	user, err := updateArray(path, arrayUpdate{
		key: l.key,
		edit: func(old User, data []byte, blank bool) ([]byte, error) {
			list := l.entries(old)
			index = slices.IndexFunc(list, func(e E) bool { return l.tool(e) == l.tool(entry) })
			switch {
			case index < 0:
				kind = permission.EffectAllowlistAdded
				return appendLines(data, blank, l.key, entryIndent+l.line(entry)+",\n")
			case list[index] == entry:
				return nil, nil
			}
			kind = permission.EffectAllowlistUpdated
			return replaceDigest(data, l.key, l.member, index, l.digest(entry))
		},
		holds: func(old, updated User) bool {
			want := slices.Clone(l.entries(old))
			if index < 0 {
				want = append(want, entry)
			} else {
				want[index] = entry
			}
			return slices.Equal(l.entries(updated), want)
		},
	})
	if err != nil {
		return User{}, 0, err
	}
	return user, kind, nil
}

func extensionAllowLine(entry permission.ExtensionAllowEntry) string {
	return "{ tool = " + Quote(entry.Tool) + ", sha256 = " + Quote(entry.SHA256) + " }"
}

func mcpAllowLine(entry permission.MCPAllowEntry) string {
	return "{ tool = " + Quote(entry.Tool) + ", fingerprint = " + Quote(entry.Fingerprint) + " }"
}

func updateArray(path string, u arrayUpdate) (_ User, err error) {
	target, err := resolveTarget(path)
	if err != nil {
		return User{}, err
	}
	unlock, err := lockFile(context.Background(), target)
	if err != nil {
		return User{}, err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	mode, data, err := currentFile(target)
	if err != nil {
		return User{}, err
	}
	old := User{}
	blank := data == nil
	if data != nil {
		doc, err := decodeDoc(path, data)
		if err != nil {
			return User{}, err
		}
		blank = len(doc) == 0
		if !blank {
			if old, err = validateUser(path, doc); err != nil {
				return User{}, err
			}
		}
	}
	updated, err := u.edit(old, data, blank)
	if err != nil {
		return User{}, err
	}
	if updated == nil {
		return old, nil
	}
	user, err := DecodeUser(path, updated)
	if err != nil {
		return User{}, fmt.Errorf("the updated file would not load, so it was not written: %w", err)
	}
	if !u.holds(old, user) {
		return User{}, errors.New("the updated file would not hold exactly the new entries, so it was not written")
	}
	if err := writeAtomic(target, updated, mode); err != nil {
		return User{}, err
	}
	return LoadUser(path)
}

func appendLines(data []byte, blank bool, key, lines string) ([]byte, error) {
	if lines == "" {
		return nil, nil
	}
	if blank {
		return appendBlock(data, newUserFile(key, lines)), nil
	}
	return insertLines(data, key, lines)
}

func resolveTarget(path string) (string, error) {
	target := path
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	} else if broken := brokenLink(path); broken != nil {
		return "", userError(path, "%v", broken)
	}
	if err := createDir(filepath.Dir(target)); err != nil {
		return "", fmt.Errorf("creating the config folder: %w", err)
	}
	return target, nil
}

func lockFile(ctx context.Context, target string) (func() error, error) {
	name := target + ".lock"
	f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file %s: %w", name, err)
	}
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() error {
				uerr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				if uerr != nil {
					uerr = fmt.Errorf("unlocking %s: %w", name, uerr)
				}
				return errors.Join(uerr, closeLock(f, name))
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return nil, errors.Join(fmt.Errorf("locking %s: %w", name, err), closeLock(f, name))
		}
		if time.Now().After(deadline) {
			return nil, errors.Join(fmt.Errorf("%s is locked by another process, probably another Zest writing to it, and was still locked after %s (lock file %s)", target, lockWait, name), closeLock(f, name))
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(fmt.Errorf("%s is locked by another process, and Zest stopped waiting for it: %w", target, ctx.Err()), closeLock(f, name))
		case <-time.After(lockPoll):
		}
	}
}

func closeLock(f *os.File, name string) error {
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing the lock file %s: %w", name, err)
	}
	return nil
}

func currentFile(target string) (fs.FileMode, []byte, error) {
	info, err := os.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return newUserFileMode, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	if !info.Mode().IsRegular() {
		return 0, nil, fmt.Errorf("%s is not a regular file", target)
	}
	data, err := readUserFile(target)
	if err != nil {
		return 0, nil, err
	}
	return info.Mode().Perm(), data, nil
}

func newUserFile(key, lines string) []byte {
	return fmt.Appendf(nil, "schema_version = %d\n\n[permissions]\n%s = [\n%s]\n", UserSchemaVersion, key, lines)
}

func appendBlock(data, block []byte) []byte {
	var b bytes.Buffer
	b.Write(data)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.Write(block)
	return b.Bytes()
}

func entryLines(entries []permission.Entry) string {
	var b bytes.Buffer
	for _, e := range entries {
		b.WriteString(entryIndent + e.String() + ",\n")
	}
	return b.String()
}

type allowSite struct {
	inTable  bool
	hasTable bool
	tableEnd int
	open     int
	close    int
	found    bool
}

func locateArray(data []byte, key string) (allowSite, error) {
	var site allowSite
	p := unstable.Parser{}
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		expr := p.Expression()
		switch expr.Kind {
		case unstable.Table:
			table = keyParts(expr.Key())
			if slices.Equal(table, []string{"permissions"}) {
				site.hasTable = true
				site.tableEnd = lineEnd(data, keyEnd(expr.Key()))
			}
		case unstable.ArrayTable:
			table = append(keyParts(expr.Key()), "[]")
		case unstable.KeyValue:
			full := append(slices.Clone(table), keyParts(expr.Key())...)
			if slices.Equal(table, []string{"permissions"}) {
				site.tableEnd = lineEnd(data, int(expr.Raw.Offset+expr.Raw.Length))
			}
			if slices.Equal(full, []string{"permissions"}) {
				return site, errors.New("the [permissions] table is written inline; add the entry by hand")
			}
			if !slices.Equal(full, []string{"permissions", key}) {
				continue
			}
			if expr.Value().Kind != unstable.Array {
				return site, fmt.Errorf("permissions.%s is not an array", key)
			}
			end := int(expr.Raw.Offset + expr.Raw.Length)
			if end < 1 || end > len(data) || data[end-1] != ']' {
				return site, fmt.Errorf("couldn't find the end of the %s array", key)
			}
			open, err := arrayOpen(data, key, int(expr.Raw.Offset), end)
			if err != nil {
				return site, err
			}
			site.found, site.open, site.close = true, open, end-1
			site.inTable = slices.Equal(table, []string{"permissions"})
		}
	}
	if err := p.Error(); err != nil {
		return site, err
	}
	return site, nil
}

func keyParts(it unstable.Iterator) []string {
	var parts []string
	for it.Next() {
		parts = append(parts, string(it.Node().Data))
	}
	return parts
}

func arrayOpen(data []byte, key string, start, end int) (int, error) {
	i := start
	for i < end {
		switch data[i] {
		case '"', '\'':
			j, err := skipString(data, i, end)
			if err != nil {
				return 0, err
			}
			i = j
			continue
		case '=':
			j := i + 1
			for j < end && (data[j] == ' ' || data[j] == '\t') {
				j++
			}
			if j < end && data[j] == '[' {
				return j, nil
			}
			return 0, fmt.Errorf("couldn't find the start of the %s array", key)
		}
		i++
	}
	return 0, fmt.Errorf("couldn't find the start of the %s array", key)
}

func skipString(data []byte, i, end int) (int, error) {
	q := data[i]
	if i+2 < end && data[i+1] == q && data[i+2] == q {
		closing := []byte{q, q, q}
		j := i + 3
		for j < end {
			if q == '"' && data[j] == '\\' {
				j += 2
				continue
			}
			if bytes.HasPrefix(data[j:end], closing) {
				j += 3
				for j < end && data[j] == q {
					j++
				}
				return j, nil
			}
			j++
		}
		return 0, errors.New("unterminated string")
	}
	j := i + 1
	for j < end {
		switch {
		case q == '"' && data[j] == '\\':
			j += 2
			continue
		case data[j] == q:
			return j + 1, nil
		case data[j] == '\n':
			return 0, errors.New("unterminated string")
		}
		j++
	}
	return 0, errors.New("unterminated string")
}

type arrayShape struct {
	lastEnd  int
	hasValue bool
	trailing bool
}

func scanArray(data []byte, open, closeAt int) (arrayShape, error) {
	var shape arrayShape
	depth := 0
	i := open + 1
	for i < closeAt {
		c := data[i]
		switch {
		case c == '"' || c == '\'':
			j, err := skipString(data, i, closeAt)
			if err != nil {
				return shape, err
			}
			i = j
			if depth == 0 {
				shape.lastEnd, shape.hasValue, shape.trailing = i, true, false
			}
			continue
		case c == '#':
			for i < closeAt && data[i] != '\n' {
				i++
			}
			continue
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
			if depth < 0 {
				return shape, errors.New("unbalanced array")
			}
			if depth == 0 {
				shape.lastEnd, shape.hasValue, shape.trailing = i+1, true, false
			}
		case c == ',' && depth == 0:
			shape.trailing = true
		}
		i++
	}
	if depth != 0 {
		return shape, errors.New("unbalanced array")
	}
	return shape, nil
}

func replaceDigest(data []byte, key, member string, index int, digest string) ([]byte, error) {
	start, end, err := digestRange(data, key, member, index)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w; change the %s by hand", key, err, member)
	}
	var b bytes.Buffer
	b.Write(data[:start])
	b.WriteString(Quote(digest))
	b.Write(data[end:])
	return b.Bytes(), nil
}

func digestRange(data []byte, key, member string, index int) (int, int, error) {
	site, err := locateArray(data, key)
	if err != nil {
		return 0, 0, err
	}
	if !site.found {
		return 0, 0, fmt.Errorf("permissions.%s isn't written as an array of inline tables", key)
	}
	const lead = "v = "
	p := unstable.Parser{}
	p.Reset(append([]byte(lead), data[site.open:site.close+1]...))
	if !p.NextExpression() {
		if err := p.Error(); err != nil {
			return 0, 0, err
		}
		return 0, 0, fmt.Errorf("couldn't read the %s array", key)
	}
	items := p.Expression().Value().Children()
	for i := 0; items.Next(); i++ {
		if i != index {
			continue
		}
		item := items.Node()
		if item.Kind != unstable.InlineTable {
			return 0, 0, fmt.Errorf("item %d isn't an inline table", i+1)
		}
		members := item.Children()
		for members.Next() {
			node := members.Node()
			value := node.Value()
			if slices.Equal(keyParts(node.Key()), []string{member}) && value.Kind == unstable.String {
				start := site.open + int(value.Raw.Offset) - len(lead)
				return start, start + int(value.Raw.Length), nil
			}
		}
		return 0, 0, fmt.Errorf("item %d has no %s string", i+1, member)
	}
	return 0, 0, fmt.Errorf("it has no item %d", index+1)
}

func insertLines(data []byte, key, lines string) ([]byte, error) {
	site, err := locateArray(data, key)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w", key, err)
	}
	if !site.found {
		block := key + " = [\n" + lines + "]\n"
		if !site.hasTable {
			return appendBlock(data, []byte("\n[permissions]\n"+block)), nil
		}
		var b bytes.Buffer
		b.Write(data[:site.tableEnd])
		if site.tableEnd > 0 && data[site.tableEnd-1] != '\n' {
			b.WriteByte('\n')
		}
		b.WriteString(block)
		b.Write(data[site.tableEnd:])
		return b.Bytes(), nil
	}
	shape, err := scanArray(data, site.open, site.close)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w", key, err)
	}
	insertAt := site.close
	lineStart := bytes.LastIndexByte(data[:site.close], '\n') + 1
	prefix := "\n"
	if lineStart > site.open && len(bytes.TrimLeft(data[lineStart:site.close], " \t")) == 0 {
		insertAt, prefix = lineStart, ""
	}
	var b bytes.Buffer
	if shape.hasValue && !shape.trailing {
		b.Write(data[:shape.lastEnd])
		b.WriteByte(',')
		b.Write(data[shape.lastEnd:insertAt])
	} else {
		b.Write(data[:insertAt])
	}
	b.WriteString(prefix + lines)
	b.Write(data[insertAt:])
	return b.Bytes(), nil
}

func writeAtomic(target string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(target)
	pattern := "." + filepath.Base(target) + ".tmp-*"
	if err := removeLeftovers(dir, pattern); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	name := tmp.Name()
	werr := fillTemp(tmp, data, mode)
	if cerr := tmp.Close(); cerr != nil {
		werr = errors.Join(werr, fmt.Errorf("closing %s: %w", name, cerr))
	}
	if werr != nil {
		return errors.Join(werr, removeTemp(name))
	}
	if err := os.Rename(name, target); err != nil {
		return errors.Join(err, removeTemp(name))
	}
	if err := syncFolder(dir); err != nil {
		return fmt.Errorf("%s was written, but %w", target, err)
	}
	return nil
}

func removeLeftovers(dir, pattern string) error {
	names, err := fs.Glob(os.DirFS(dir), pattern)
	if err != nil {
		return fmt.Errorf("looking for temporary files an interrupted write left in %s: %w", dir, err)
	}
	for _, name := range names {
		name = filepath.Join(dir, name)
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("checking the temporary file %s: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := removeTemp(name); err != nil {
			return err
		}
	}
	return nil
}

func fillTemp(tmp *os.File, data []byte, mode fs.FileMode) error {
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	return tmp.Sync()
}

func removeTemp(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the temporary file %s: %w", name, err)
	}
	return nil
}

func syncFolder(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("opening %s to make the new file durable: %w", dir, err)
	}
	serr := d.Sync()
	if serr != nil {
		serr = fmt.Errorf("syncing %s to make the new file durable: %w", dir, serr)
	}
	if cerr := d.Close(); cerr != nil {
		serr = errors.Join(serr, fmt.Errorf("closing %s: %w", dir, cerr))
	}
	return serr
}
