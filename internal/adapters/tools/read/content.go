package read

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/bezmoradi/zest/internal/adapters/hide"
	"github.com/bezmoradi/zest/internal/core/agent/domain"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	maxTextBytes  = 64 << 10
	sniffBytes    = 8 << 10
	readBuffer    = 64 << 10
	maxCountBytes = 256 << 20
	maxListed     = 500
	maxScanned    = 100_000
	dirBatch      = 1024
	cutMarker     = "…"
	rangeNote     = " (offset and limit apply only to text files)"
)

type stopReason int

const (
	stopNone stopReason = iota
	stopLimit
	stopLines
	stopBytes
)

type window struct {
	first    int
	last     int
	total    int
	counted  bool
	stop     stopReason
	cutLines bool
	cutToFit bool
	maxLines int
	marked   bool
}

func (t *Tool) file(ctx context.Context, f *os.File, info fs.FileInfo, read permission.FileRead, raw bool) domain.Outcome {
	head := make([]byte, sniffBytes)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return t.failure(fmt.Sprintf("%s can't be read: %v", read.Shown, unwrapPath(err)))
	}
	head = head[:n]
	if conversation.SniffImage(head) != "" {
		return t.image(f, info, head, read)
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return t.failure(read.Shown + " looks binary: it has a NUL byte in its first 8 KiB")
	}
	head, marked := bytes.CutPrefix(head, []byte(execution.ByteOrderMark))
	return t.text(ctx, hide.NewReader(io.MultiReader(bytes.NewReader(head), f), t.cfg.Secrets, domain.HiddenKey), read, window{marked: marked}, raw)
}

func (t *Tool) image(f *os.File, info fs.FileInfo, head []byte, read permission.FileRead) domain.Outcome {
	limit := int64(conversation.MaxImageFileBytes)
	if info.Size() > limit {
		return t.failure(fmt.Sprintf("%s is an image of %s, more than the %s Zest reads for one", read.Shown, conversation.FormatSize(int(info.Size())), conversation.FormatSize(int(limit))))
	}
	rest, err := io.ReadAll(io.LimitReader(f, limit+1-int64(len(head))))
	if err != nil {
		return t.failure(fmt.Sprintf("%s can't be read: %v", read.Shown, unwrapPath(err)))
	}
	data := append(head, rest...)
	if int64(len(data)) > limit {
		return t.failure(fmt.Sprintf("%s grew past %s while it was read", read.Shown, conversation.FormatSize(int(limit))))
	}
	p, err := conversation.PrepareImage(filepath.Base(read.Path), data, t.cfg.Images)
	if err != nil {
		return t.failure(read.Shown + " " + err.Error())
	}
	described := p.Describe()
	if !p.Scaled {
		described += fmt.Sprintf(", %dx%d pixels", p.Width, p.Height)
	}
	if read.Offset > 0 || read.Limit > 0 {
		described += rangeNote
	}
	text := "[" + read.Shown + " is an image, sent with this result: " + described + "]"
	return domain.Outcome{
		Status:  domain.StatusCompleted,
		Content: t.cfg.Sanitizer.Sanitize(text),
		Images:  []conversation.Image{p.Image},
		Summary: fmt.Sprintf("an image, %dx%d pixels", p.Width, p.Height),
	}
}

func (t *Tool) text(ctx context.Context, r io.Reader, read permission.FileRead, w window, raw bool) domain.Outcome {
	br := bufio.NewReaderSize(r, readBuffer)
	var body, selected strings.Builder
	w.first, w.maxLines = max(read.Offset, 1), t.cfg.MaxLines
	line := 0
	for {
		text, cut, err := readLine(ctx, br, t.cfg.MaxLineChars)
		if errors.Is(err, io.EOF) {
			w.total, w.counted = line, true
			break
		}
		if ctx.Err() != nil {
			return cancelled()
		}
		if err != nil {
			return t.failure(fmt.Sprintf("%s can't be read: %v", read.Shown, unwrapPath(err)))
		}
		line++
		if line < w.first {
			continue
		}
		shown := numbered(line, text, cut)
		if w.last == 0 && len(shown) > maxTextBytes {
			text, w.cutToFit = fitted(line, text), true
			shown = numbered(line, text, true)
		}
		w.stop = w.next(read.Limit, body.Len(), len(shown))
		if w.stop != stopNone {
			rest, counted, err := countLines(ctx, br)
			if err != nil {
				return t.failure(fmt.Sprintf("%s can't be read: %v", read.Shown, unwrapPath(err)))
			}
			if ctx.Err() != nil {
				return cancelled()
			}
			w.total, w.counted = line+rest, counted
			break
		}
		body.WriteString(shown)
		if raw {
			selected.Write(text)
			selected.WriteByte('\n')
		}
		w.last = line
		w.cutLines = w.cutLines || cut && !w.cutToFit
	}
	content, summary := w.describe(body.String(), read.Offset, t.cfg.MaxLineChars)
	out := domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   t.cfg.Sanitizer.Sanitize(content),
		Truncated: w.stop == stopLines || w.stop == stopBytes || w.cutLines || w.cutToFit,
		Summary:   summary,
	}
	if raw {
		out.Raw = &domain.RawResult{
			Source:         domain.SourceRead,
			Lead:           t.cfg.Sanitizer.Sanitize(fmt.Sprintf("[%s, %s]", read.Shown, summary)) + "\n",
			MaxOutputBytes: maxTextBytes,
			Read:           &domain.RawRead{Path: read.Path, FirstLine: w.first, LastLine: w.last, Text: domain.WholeStream(selected.String())},
		}
		if w.counted {
			out.Raw.Read.TotalLines = w.total
		}
	}
	return out
}

func (w *window) next(limit, written, adding int) stopReason {
	shown := 0
	if w.last > 0 {
		shown = w.last - w.first + 1
	}
	switch {
	case limit > 0 && shown == limit:
		return stopLimit
	case shown == w.maxLines:
		return stopLines
	case written+adding > maxTextBytes:
		return stopBytes
	}
	return stopNone
}

func (w window) describe(body string, offset, lineChars int) (string, string) {
	total := strconv.Itoa(w.total)
	if !w.counted {
		total = "at least " + total
	}
	unit := "lines"
	if w.total == 1 {
		unit = "line"
	}
	switch {
	case w.total == 0 && w.marked:
		return "[the file is empty but for a byte order mark]", "empty file"
	case w.total == 0:
		return "[the file is empty]", "empty file"
	case w.last == 0:
		return fmt.Sprintf("[the file has %s, so offset %d is past its end]", total+" "+unit, offset),
			fmt.Sprintf("nothing at line %d of %s", offset, total)
	}
	lines := fmt.Sprintf("lines %d-%d of %s", w.first, w.last, total)
	footer := lines
	switch {
	case w.counted && w.last == w.total && w.first == 1:
		footer += ": the whole file"
	case w.counted && w.last == w.total:
		footer += ": the end of the file"
	default:
		switch w.stop {
		case stopLines:
			footer += ", the most one call shows"
		case stopBytes:
			footer += ", cut at 64 KiB"
		}
		footer += fmt.Sprintf("; to read on, call read with offset %d", w.last+1)
	}
	if w.cutLines {
		footer += fmt.Sprintf("; lines ending in %s were cut at %s", cutMarker, plural(lineChars, "character"))
	}
	if w.cutToFit {
		footer += fmt.Sprintf("; line %d was cut to fit in 64 KiB", w.first)
	}
	if w.marked && w.first == 1 {
		footer += "; the file starts with a byte order mark, not shown here, which an edit keeps"
	}
	return body + "\n[" + footer + "]", lines
}

func numbered(line int, text []byte, cut bool) string {
	marker := ""
	if cut {
		marker = cutMarker
	}
	return fmt.Sprintf("%6d\t%s%s\n", line, text, marker)
}

func fitted(line int, text []byte) []byte {
	room := maxTextBytes - len(numbered(line, nil, true))
	for room > 0 && !utf8.RuneStart(text[room]) {
		room--
	}
	return text[:room]
}

func readLine(ctx context.Context, br *bufio.Reader, maxRunes int) ([]byte, bool, error) {
	maxBytes := maxRunes * utf8.UTFMax
	var kept []byte
	size := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		chunk, err := br.ReadSlice('\n')
		data := chunk
		if err == nil {
			data = chunk[:len(chunk)-1]
		}
		size += len(data)
		if room := maxBytes + 1 - len(kept); room > 0 {
			kept = append(kept, data[:min(room, len(data))]...)
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && size == 0:
			return nil, false, io.EOF
		case err != nil && !errors.Is(err, io.EOF):
			return nil, false, err
		}
		return trimLine(kept, size, maxRunes)
	}
}

func trimLine(kept []byte, size, maxRunes int) ([]byte, bool, error) {
	if size <= maxRunes*utf8.UTFMax && utf8.RuneCount(kept) <= maxRunes {
		return bytes.TrimSuffix(kept, []byte("\r")), false, nil
	}
	end, runes := 0, 0
	for end < len(kept) && runes < maxRunes {
		_, width := utf8.DecodeRune(kept[end:])
		end += width
		runes++
	}
	return kept[:end], true, nil
}

func countLines(ctx context.Context, br *bufio.Reader) (int, bool, error) {
	buf := make([]byte, readBuffer)
	lines, read := 0, 0
	last := byte('\n')
	for read < maxCountBytes {
		if ctx.Err() != nil {
			return lines, false, nil
		}
		n, err := br.Read(buf)
		if n > 0 {
			lines += bytes.Count(buf[:n], []byte("\n"))
			last = buf[n-1]
			read += n
		}
		if errors.Is(err, io.EOF) {
			if last != '\n' {
				lines++
			}
			return lines, true, nil
		}
		if err != nil {
			return 0, false, err
		}
	}
	return lines, false, nil
}

func (t *Tool) listing(ctx context.Context, f *os.File, read permission.FileRead, raw bool) domain.Outcome {
	var names []string
	total := 0
	for {
		if ctx.Err() != nil {
			return cancelled()
		}
		entries, err := f.ReadDir(dirBatch)
		for _, e := range entries {
			total++
			if len(names) == maxScanned {
				continue
			}
			entry := e.Name()
			if e.IsDir() {
				entry += "/"
			}
			names = append(names, entry)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return t.failure(fmt.Sprintf("%s can't be listed: %v", read.Shown, unwrapPath(err)))
		}
	}
	slices.Sort(names)
	shown := names[:min(len(names), maxListed)]
	var footer string
	switch {
	case total == 0:
		footer = "the folder is empty"
	case total <= maxListed:
		footer = countEntries(total) + "; folders end with /"
	case total <= maxScanned:
		footer = fmt.Sprintf("the first %d of %d entries by name; %d more not shown; folders end with /", maxListed, total, total-maxListed)
	default:
		footer = fmt.Sprintf("%d of %d entries, sorted among the first %d read; %d more not shown; folders end with /", maxListed, total, maxScanned, total-maxListed)
	}
	if total > maxListed {
		footer += "; search with name and path finds the rest"
	}
	if read.Offset > 0 || read.Limit > 0 {
		footer += rangeNote
	}
	content := "[" + footer + "]"
	if len(shown) > 0 {
		content = strings.Join(shown, "\n") + "\n\n" + content
	}
	out := domain.Outcome{
		Status:    domain.StatusCompleted,
		Content:   t.cfg.Sanitizer.Sanitize(content),
		Truncated: total > maxListed,
		Summary:   "a folder of " + countEntries(total),
	}
	if raw {
		text := strings.Join(shown, "\n")
		if text != "" {
			text += "\n"
		}
		out.Raw = &domain.RawResult{
			Source:         domain.SourceRead,
			Lead:           t.cfg.Sanitizer.Sanitize("["+read.Shown+", "+footer+"]") + "\n",
			MaxOutputBytes: maxTextBytes,
			Read:           &domain.RawRead{Path: read.Path, FirstLine: min(1, len(shown)), LastLine: len(shown), TotalLines: total, Text: domain.WholeStream(text)},
		}
	}
	return out
}

func countEntries(n int) string {
	switch n {
	case 0:
		return "no entries"
	case 1:
		return "1 entry"
	}
	return strconv.Itoa(n) + " entries"
}
