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
	"strings"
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
	edit  func(old User, data []byte, blank bool) ([]byte, error)
	holds func(old, updated User) bool
}

func AddAllow(src Sources, entries []permission.Entry) (int, error) {
	for _, e := range entries {
		if err := e.Validate(); err != nil {
			return 0, fmt.Errorf("%s: %w", e, err)
		}
	}
	var added []permission.Entry
	err := updateArray(src, allowKey, arrayUpdate{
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
	return len(added), err
}

func AddMCPTool(src Sources, entry permission.MCPAllowEntry) (permission.EffectKind, error) {
	if !ValidMCPToolName(entry.Tool) {
		return 0, fmt.Errorf("%s isn't an MCP tool name", Quote(entry.Tool))
	}
	if !ValidMCPFingerprint(entry.Fingerprint) {
		return 0, fmt.Errorf("%s isn't an MCP tool fingerprint", Quote(entry.Fingerprint))
	}
	return addToolEntry(src, toolList[permission.MCPAllowEntry]{key: "allow_mcp_tools", member: "fingerprint", entries: func(u User) []permission.MCPAllowEntry { return u.AllowMCPTools }, tool: func(e permission.MCPAllowEntry) string { return e.Tool }, digest: func(e permission.MCPAllowEntry) string { return e.Fingerprint }, line: mcpAllowLine}, entry)
}

func AddExtensionTool(src Sources, entry permission.ExtensionAllowEntry) (permission.EffectKind, error) {
	if !ValidExtensionToolName(entry.Tool) {
		return 0, fmt.Errorf("%s isn't an extension tool name", Quote(entry.Tool))
	}
	if !sha256Hex(entry.SHA256) {
		return 0, fmt.Errorf("%s isn't a module's SHA-256", Quote(entry.SHA256))
	}
	return addToolEntry(src, toolList[permission.ExtensionAllowEntry]{key: "allow_extension_tools", member: "sha256", entries: func(u User) []permission.ExtensionAllowEntry { return u.AllowExtensionTools }, tool: func(e permission.ExtensionAllowEntry) string { return e.Tool }, digest: func(e permission.ExtensionAllowEntry) string { return e.SHA256 }, line: extensionAllowLine}, entry)
}

type toolList[E comparable] struct {
	key     string
	member  string
	entries func(User) []E
	tool    func(E) string
	digest  func(E) string
	line    func(E) string
}

func addToolEntry[E comparable](src Sources, l toolList[E], entry E) (permission.EffectKind, error) {
	kind := permission.EffectAllowlistHad
	index := -1
	err := updateArray(src, "permissions."+l.key, arrayUpdate{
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
		return 0, err
	}
	return kind, nil
}

func extensionAllowLine(entry permission.ExtensionAllowEntry) string {
	return "{ tool = " + Quote(entry.Tool) + ", sha256 = " + Quote(entry.SHA256) + " }"
}

func mcpAllowLine(entry permission.MCPAllowEntry) string {
	return "{ tool = " + Quote(entry.Tool) + ", fingerprint = " + Quote(entry.Fingerprint) + " }"
}

func updateArray(src Sources, key string, u arrayUpdate) error {
	paths, err := Locate(src)
	if err != nil {
		return err
	}
	path := paths.UserConfig()
	return changeUser(context.Background(), src, path, key, func(data []byte, old User, blank bool) ([]byte, error) {
		return u.edit(old, data, blank)
	}, func(old User, data []byte) error {
		updated, err := DecodeUser(path, data)
		if err != nil {
			return err
		}
		if !u.holds(old, updated) {
			return notExactly(key)
		}
		return nil
	})
}

func notExactly(key string) error {
	return fmt.Errorf("the file wouldn't hold exactly the changed %s", key)
}

func changeUser(ctx context.Context, src Sources, path, key string, change func(data []byte, old User, blank bool) ([]byte, error), check func(old User, data []byte) error) error {
	return withUserFile(ctx, path, func(f userFile) error {
		old, blank, err := f.user()
		if err != nil {
			return err
		}
		updated, err := change(f.data, old, blank)
		if err != nil {
			if ee, ok := errors.AsType[*EditError](err); ok {
				ee.Path = path
			}
			return err
		}
		if updated == nil {
			return nil
		}
		if _, err := decodeDoc(path, updated); err != nil {
			return &EditError{Path: path, Problem: key + " isn't written the way Zest writes it"}
		}
		if err := check(old, updated); err != nil {
			return &ValueError{Problem: err.Error() + "; nothing was written"}
		}
		if err := f.writeSaved(src, f.data, updated); err != nil {
			return err
		}
		written, err := readUserFile(path)
		if err != nil {
			return fmt.Errorf("reading %s again: %w", path, err)
		}
		if err := check(old, written); err != nil {
			return fmt.Errorf("%s changed after it was written: %w", path, err)
		}
		return nil
	})
}

type userFile struct {
	path   string
	target string
	mode   fs.FileMode
	mark   []byte
	data   []byte
}

func (f userFile) write(data []byte) error {
	if len(f.mark)+len(data) > maxUserFileBytes {
		return userError(f.path, "with this change it would be larger than 1 MiB, the most Zest reads; nothing was written")
	}
	return writeAtomic(f.target, slices.Concat(f.mark, data), f.mode)
}

func (f userFile) writeSaved(src Sources, before, updated []byte) error {
	write := func() error {
		if bytes.Equal(updated, f.data) {
			return nil
		}
		return f.write(updated)
	}
	was, wasErr := f.decoded(before)
	is, isErr := f.decoded(updated)
	if src.Writing == nil || wasErr != nil || isErr != nil {
		return write()
	}
	done := src.Writing(was, is)
	err := write()
	done(err == nil)
	return err
}

func (f userFile) decoded(data []byte) (User, error) {
	if data == nil {
		return unsetUser(), nil
	}
	user, err := DecodeUser(f.path, data)
	user.Found = true
	return user, err
}

func withUserFile(ctx context.Context, path string, do func(f userFile) error) (err error) {
	target, err := resolveTarget(path)
	if err != nil {
		return err
	}
	unlock, err := lockFile(ctx, target)
	if err != nil {
		return err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	mode, data, err := currentFile(target)
	if err != nil {
		return userError(path, "%v", err)
	}
	f := userFile{path: path, target: target, mode: mode, data: data}
	if bytes.HasPrefix(data, byteOrderMark) {
		f.mark, f.data = data[:len(byteOrderMark)], data[len(byteOrderMark):]
	}
	return do(f)
}

func (f userFile) user() (user User, blank bool, err error) {
	if f.data == nil {
		return unsetUser(), true, nil
	}
	doc, err := decodeDoc(f.path, f.data)
	if err != nil || len(doc) == 0 {
		return unsetUser(), true, err
	}
	user, err = validateUser(f.path, doc)
	return user, false, err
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
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		err = brokenLink(path)
	case err == nil && !info.Mode().IsRegular():
		err = errNotRegular
	case err == nil:
		target, err = filepath.EvalSymlinks(path)
	}
	if err != nil {
		return "", userError(path, "%v", err)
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
	hasTable bool
	dotted   bool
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
				return site, &EditError{Problem: "the [permissions] table is written inline"}
			}
			if len(table) == 0 && full[0] == "permissions" {
				site.dotted = true
			}
			if !slices.Equal(full, []string{"permissions", key}) {
				continue
			}
			keyed := keyEnd(expr.Key())
			site.found = true
			site.open = keyed + bytes.IndexByte(data[keyed:], '[')
			site.close = int(expr.Raw.Offset+expr.Raw.Length) - 1
		}
	}
	if err := p.Error(); err != nil {
		return site, err
	}
	return site, nil
}

func foundArray(data []byte, key string) (allowSite, error) {
	site, err := locateArray(data, key)
	if err == nil && !site.found {
		err = &EditError{Problem: "permissions." + key + " isn't written as an array"}
	}
	return site, err
}

func keyParts(it unstable.Iterator) []string {
	var parts []string
	for it.Next() {
		parts = append(parts, string(it.Node().Data))
	}
	return parts
}

type arrayEntry struct {
	start int
	end   int
	comma int
}

const noComma = -1

func arrayEntries(data []byte, site allowSite) []arrayEntry {
	var entries []arrayEntry
	depth := 0
	next := 0
	for i := site.open + 1; i < site.close; i = next {
		next = i + 1
		switch data[i] {
		case '"', '\'':
			next = stringEnd(data, i)
		case '#':
			next = lineEnd(data, i)
		case '[', '{':
			if depth == 0 {
				entries = append(entries, arrayEntry{start: i, comma: noComma})
			}
			depth++
		case ']', '}':
			depth--
			if depth == 0 {
				entries[len(entries)-1].end = next
			}
		case ',':
			if depth == 0 {
				entries[len(entries)-1].comma = i
			}
		}
	}
	return entries
}

func stringEnd(data []byte, start int) int {
	quote := data[start : start+1]
	if triple := bytes.Repeat(quote, 3); bytes.HasPrefix(data[start:], triple) {
		quote = triple
	}
	i := start + len(quote)
	for !bytes.HasPrefix(data[i:], quote) {
		if quote[0] == '"' && data[i] == '\\' {
			i++
		}
		i++
	}
	i += len(quote)
	for len(quote) > 1 && data[i] == quote[0] {
		i++
	}
	return i
}

func replaceDigest(data []byte, key, member string, index int, digest string) ([]byte, error) {
	site, err := foundArray(data, key)
	if err != nil {
		return nil, err
	}
	start, end, err := digestRange(data, site, key, member, index)
	if err != nil {
		return nil, fmt.Errorf("couldn't update the %s array: %w; change the %s by hand", key, err, member)
	}
	var b bytes.Buffer
	b.Write(data[:start])
	b.WriteString(Quote(digest))
	b.Write(data[end:])
	return b.Bytes(), nil
}

func digestRange(data []byte, site allowSite, key, member string, index int) (int, int, error) {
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
		return nil, err
	}
	if !site.found {
		if site.dotted {
			return nil, &EditError{Problem: "the [permissions] table is written with dotted keys"}
		}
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
	entries := arrayEntries(data, site)
	insertAt := site.close
	lineStart := bytes.LastIndexByte(data[:site.close], '\n') + 1
	prefix := "\n"
	if lineStart > site.open && len(bytes.TrimLeft(data[lineStart:site.close], " \t")) == 0 {
		insertAt, prefix = lineStart, ""
	}
	var b bytes.Buffer
	if n := len(entries); n > 0 && entries[n-1].comma == noComma {
		b.Write(data[:entries[n-1].end])
		b.WriteByte(',')
		b.Write(data[entries[n-1].end:insertAt])
	} else {
		b.Write(data[:insertAt])
	}
	b.WriteString(prefix + lines)
	b.Write(data[insertAt:])
	return b.Bytes(), nil
}

func writeAtomic(target string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(target)
	prefix := "." + filepath.Base(target) + ".tmp-"
	if err := removeLeftovers(dir, prefix); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, prefix+"*")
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

func removeLeftovers(dir, prefix string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("looking for temporary files an interrupted write left in %s: %w", dir, err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) || !entry.Type().IsRegular() {
			continue
		}
		if err := removeTemp(filepath.Join(dir, entry.Name())); err != nil {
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
