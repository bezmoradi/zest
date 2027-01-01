package domain

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
	execution "github.com/bezmoradi/zest/internal/core/execution/domain"
	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

const (
	DoorBadRequest    = "bad_request"
	DoorTooLarge      = "too_large"
	DoorTimedOut      = "timed_out"
	DoorCancelled     = "cancelled"
	DoorDenied        = "denied"
	DoorReadOnly      = "read_only"
	DoorLimit         = "limit"
	DoorNotInDescribe = "not_in_describe"
	DoorFailed        = "failed"
	DoorNoSpace       = "nospc"
	DoorNoUser        = "no_user"
)

const (
	MaxDoorOperations      = 1000
	MaxDoorRecordText      = 1 << 10
	MaxDoorRecord          = 8 << 10
	doorRecordFrame        = 1 << 10
	doorRecordCutMark      = 64
	MaxDoorTranscriptLines = 20
	minDoorTimeout         = 1
	maxDoorTimeout         = 600
	defaultDoorExecOutput  = 1 << 20
	maxDoorExecOutput      = 16 << 20
	MaxDoorHTTPBody        = 16 << 20
	MaxDoorHTTPHeaders     = 64 << 10
	MaxDoorHTTPRedirects   = 5
	maxDoorHTTPMethod      = 32
	MaxDoorDialWait        = 30 * time.Second
	MaxDoorTLSWait         = 10 * time.Second
	MaxDoorIdleWait        = 90 * time.Second
	maxDoorRequestBytes    = 22 << 20
	maxDoorFilePaths       = 1000
	MaxDoorNetHandles      = 64
	MaxDoorNetPeers        = 1000
	maxDoorNetData         = 1 << 20
	maxDoorNetPEM          = 1 << 20
	maxDoorNetALPN         = 8
	maxDoorNetTimeoutMS    = 600000
	doorNetNoWait          = time.Millisecond
	minHiddenEnvValue      = 8
	maxDoorModelCalls      = 20
	maxDoorModelTokens     = 16384
	maxDoorModelBytes      = 1 << 20
	maxDoorShowBytes       = 2 << 10
	maxDoorChoices         = 9
	stateCapBytes          = 256 << 20
	stateSizeUnit          = 1 << 20
)

const (
	NetOpConnect = "connect"
	NetOpListen  = "listen"
	NetOpAccept  = "accept"

	NetEndedClosed     = "closed"
	NetEndedPeerClosed = "peer_closed"
	NetEndedTimedOut   = "timed_out"
	NetEndedError      = "error"
	NetEndedRequestEnd = "request_end"

	NetTCP = "tcp"
	NetUDP = "udp"
)

var (
	changingDoors = []permission.DoorKind{permission.DoorFilesWrite, permission.DoorExec}
	networkDoors  = []permission.DoorKind{permission.DoorHTTP, permission.DoorNetConnect, permission.DoorNetListen}
)

type DoorScope struct {
	SessionID string
	CallID    string
	Root      string
	Kind      string
	Tool      string
	Closed    []permission.DoorKind
}

func ClosedDoors(kind string, readOnly, changesClosed bool) []permission.DoorKind {
	var closed []permission.DoorKind
	if readOnly || changesClosed || DrawsOnScreen(kind) {
		closed = append(closed, changingDoors...)
	}
	if readOnly && (kind == KindTool || DrawsOnScreen(kind)) {
		closed = append(closed, networkDoors...)
	}
	if DrawsOnScreen(kind) {
		closed = append(closed, permission.DoorUser)
	}
	return closed
}

func (s DoorScope) Closes(kind permission.DoorKind) bool { return slices.Contains(s.Closed, kind) }

func (s DoorScope) MayWrite(door permission.Door) bool {
	return door.Kind == permission.DoorState || door.Writes() && !s.Closes(permission.DoorFilesWrite)
}

func WithheldVariable(doors []permission.Door, keys []string) string {
	i := slices.IndexFunc(doors, func(d permission.Door) bool {
		return d.Kind == permission.DoorEnv && (slices.Contains(keys, d.Target) || strings.HasPrefix(d.Target, execution.OwnVariables) || telemetryHeaders(d.Target))
	})
	if i < 0 {
		return ""
	}
	return fmt.Sprintf("grants %s, a variable no extension may get", doors[i])
}

func telemetryHeaders(name string) bool {
	return strings.HasPrefix(name, "OTEL_EXPORTER_OTLP_") && strings.HasSuffix(name, "HEADERS")
}

func (s DoorScope) Asker(entry string) string {
	switch s.Kind {
	case KindOutputFilter:
		return fmt.Sprintf("%s (a filter on %s)", entry, s.Tool)
	case KindCommandCheck, KindEditCheck:
		return fmt.Sprintf("%s (a check on %s)", entry, s.Tool)
	case KindPanel:
		return entry + " (its items beside the input)"
	case KindView:
		return fmt.Sprintf("%s (its view of %s)", entry, s.Tool)
	case KindAnswer:
		return entry + " (its look of answers)"
	case KindCommand:
		return fmt.Sprintf("%s (its command /%s)", entry, s.Tool)
	case KindCompletion:
		return entry + " (its completions)"
	}
	return fmt.Sprintf("%s (its tool %s)", entry, s.Tool)
}

type DoorExec struct {
	Entry          string
	Argv           []string
	Dir            string
	Stdin          string
	Timeout        time.Duration
	MaxOutputBytes int
}

func (x DoorExec) Line() string { return execution.CommandLine(x.Argv) }

const (
	DoorModelUser      = "user"
	DoorModelAssistant = "assistant"
)

type DoorModelMessage struct {
	Role string
	Text string
}

type DoorModel struct {
	System    string
	Messages  []DoorModelMessage
	MaxTokens int
}

type DoorModelResult struct {
	Text         string
	Stop         string
	InputTokens  int64
	OutputTokens int64
	CostMicroUSD int64
	CostUnknown  bool
	Refused      *DoorError
}

const (
	DoorUserShow = "show"
	DoorUserAsk  = "ask"
)

type DoorAnswer struct {
	Answer  string
	Refused *DoorError
}

type DoorUserUse struct {
	Op     string
	Text   string
	Answer string
}

func ModelStop(kind conversation.StopKind) string {
	switch kind {
	case conversation.StopFinished:
		return "finished"
	case conversation.StopOutputLimit:
		return "output_limit"
	case conversation.StopContextLimit:
		return "context_limit"
	case conversation.StopRefused:
		return "refused"
	}
	return "other"
}

type DoorFile struct {
	Entry      string
	Write      bool
	Change     string
	Path       string
	Reached    string
	RealRoot   string
	GitDirs    []string
	GitUnclear error
	OverLimit  string
}

type DoorFileAnswer struct {
	Refused *DoorError
	Asked   bool
}

type DoorFiles struct {
	Read    []string
	Created []string
	Changed []string
	Renamed []string
	Deleted []string
	More    int
}

func (f *DoorFiles) Paths() []string {
	if f == nil {
		return nil
	}
	return slices.Concat(f.Read, f.Created, f.Changed, f.Renamed, f.Deleted)
}

func (f *DoorFiles) Changes() int {
	if f == nil {
		return 0
	}
	return len(f.Created) + len(f.Changed) + len(f.Renamed) + len(f.Deleted)
}

type DoorError struct {
	Code    string
	Message string
}

func (e *DoorError) Error() string { return e.Code + ": " + e.Message }

type DoorExecResult struct {
	ExitCode      int
	Stdout        string
	Stderr        string
	StdoutOmitted int64
	StderrOmitted int64
	Duration      time.Duration
	Refused       *DoorError
}

type DoorCommand struct {
	CallID         string
	Argv           []string
	Root           string
	Dir            string
	Stdin          string
	Timeout        time.Duration
	MaxOutputBytes int
	HardenGit      bool
}

type DoorCommandResult struct {
	ExitCode  int
	Stdout    RawStream
	Stderr    RawStream
	TimedOut  bool
	Cancelled bool
	Duration  time.Duration
}

type DoorUse struct {
	Entry         string
	Kind          string
	CallID        string
	Door          permission.DoorKind
	Error         string
	Message       string
	Argv          []string
	Dir           string
	Stdin         string
	ExitCode      int
	Ran           bool
	Decision      string
	Method        string
	URL           string
	Status        int
	SentBytes     int64
	ReceivedBytes int64
	Remote        string
	Path          string
	Files         *DoorFiles
	Net           DoorNet
	Model         DoorModelUse
	User          DoorUserUse
	Grant         string
	Duration      time.Duration
}

type DoorModelUse struct {
	InputTokens  int64
	OutputTokens int64
	CostMicroUSD int64
	CostUnknown  bool
}

type DoorNet struct {
	Op                string
	Protocol          string
	Host              string
	Port              int
	Local             string
	TLSVersion        string
	ServerName        string
	DatagramsSent     int
	DatagramsReceived int
	Connections       int
	Ended             string
}

func (n DoorNet) target() string {
	return n.Protocol + " " + HostPort(n.Host, n.Port)
}

func HostPort(host string, port int) string {
	return host + ":" + strconv.Itoa(port)
}

func addressHost(address string) string {
	host, _, found := strings.CutLast(address, ":")
	if !found {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
}

func (u DoorUse) netLine() string {
	n := u.Net
	switch {
	case u.Error != "":
		return fmt.Sprintf("%s ⇄ %s (%s: %s)", u.Entry, u.Target(), u.Error, u.Message)
	case n.Op == NetOpAccept:
		return ""
	case n.Op == NetOpListen && n.Protocol == NetUDP:
		return fmt.Sprintf("%s listened on udp %s: %s, %s", u.Entry, n.Local, datagrams(n.DatagramsReceived, "received"), datagrams(n.DatagramsSent, "sent"))
	case n.Op == NetOpListen:
		return fmt.Sprintf("%s listened on tcp %s: %s", u.Entry, n.Local, CountOf(n.Connections, "connection", "connections"))
	}
	reached := ""
	if host := addressHost(u.Remote); host != "" {
		reached = " → " + host
	}
	if n.TLSVersion != "" {
		reached += " (TLS " + n.TLSVersion + ")"
	}
	if n.Protocol == NetUDP {
		return fmt.Sprintf("%s ⇄ %s%s: %s, %d received", u.Entry, u.Target(), reached, datagrams(n.DatagramsSent, "sent"), n.DatagramsReceived)
	}
	return fmt.Sprintf("%s ⇄ %s%s: %s sent, %s received", u.Entry, u.Target(), reached, ByteCount(int(u.SentBytes)), ByteCount(int(u.ReceivedBytes)))
}

func datagrams(n int, verb string) string { return CountOf(n, "datagram", "datagrams") + " " + verb }

func (u DoorUse) Refused() bool {
	return u.Error != "" && u.Error != DoorFailed && u.Error != DoorTimedOut
}

func (u DoorUse) Target() string {
	switch u.Door {
	case permission.DoorExec:
		return execution.CommandLine(u.Argv)
	case permission.DoorHTTP:
		return u.Method + " " + URLHost(u.URL)
	case permission.DoorNetConnect, permission.DoorNetListen:
		if u.Net.Protocol != "" {
			return u.Net.target()
		}
	case permission.DoorFilesRead, permission.DoorFilesWrite:
		if u.Path != "" {
			return u.Path
		}
	}
	return string(u.Door)
}

func StateSize(n int64) string {
	if n >= stateCapBytes {
		return fmt.Sprintf("%d MiB (full)", stateCapBytes/stateSizeUnit)
	}
	if n == 0 {
		return "empty"
	}
	if kib := fmt.Sprintf("%.1f KiB", float64(n)/(1<<10)); n < stateSizeUnit && kib != "1024.0 KiB" {
		return kib
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/stateSizeUnit)
}

func StorageFull(entry string) DoorUse {
	return DoorUse{Entry: entry, Door: permission.DoorState, Error: DoorNoSpace, Message: fmt.Sprintf("storage full (%d MiB)", stateCapBytes/stateSizeUnit)}
}

func (u DoorUse) Line(root string) string {
	switch {
	case u.Door == permission.DoorState:
		return fmt.Sprintf("%s: %s; run `zest extension clear %s` to empty it", u.Entry, u.Message, u.Entry)
	case u.User.Op == DoorUserAsk && u.Error != "":
		return fmt.Sprintf("%s asked: %s (%s: %s)", u.Entry, u.User.Text, u.Error, u.Message)
	case u.Refused():
		return u.refusedLine(root)
	case u.Door == permission.DoorExec && u.Ran:
		return fmt.Sprintf("%s ran: %s (exit %d, %s)", u.Entry, u.Target(), u.ExitCode, Seconds(u.Duration))
	case u.Door == permission.DoorExec:
		return fmt.Sprintf("%s ran: %s (%s: %s)", u.Entry, u.Target(), u.Error, u.Message)
	case u.Door == permission.DoorHTTP && u.Error != "":
		return fmt.Sprintf("%s → %s (%s: %s)", u.Entry, u.Target(), u.Error, u.Message)
	case u.Door == permission.DoorHTTP:
		return fmt.Sprintf("%s → %s (%d)", u.Entry, u.Target(), u.Status)
	case u.Door == permission.DoorNetConnect || u.Door == permission.DoorNetListen:
		return u.netLine()
	case u.Door == permission.DoorModel && u.Error != "":
		return fmt.Sprintf("%s asked the model (%s: %s)", u.Entry, u.Error, u.Message)
	case u.Door == permission.DoorModel:
		return fmt.Sprintf("%s asked the model: %s input and %s output tokens%s", u.Entry, conversation.GroupDigits(u.Model.InputTokens), conversation.GroupDigits(u.Model.OutputTokens), CostAfter(", ", conversation.Usage{CostMicroUSD: u.Model.CostMicroUSD, CostUnknown: u.Model.CostUnknown}.Spent()))
	case u.Door == permission.DoorUser && u.User.Op == DoorUserShow:
		return u.Entry + ": " + u.User.Text
	case u.Door == permission.DoorUser:
		return fmt.Sprintf("%s asked: %s → %s", u.Entry, u.User.Text, u.User.Answer)
	case u.Files != nil:
		return filesLine(u.Entry, u.Files.Changes())
	}
	return fmt.Sprintf("%s used %s", u.Entry, u.Door)
}

const refusedTargetChars = 60

func (u DoorUse) refusedLine(root string) string {
	target := u.Target()
	if u.Path != "" && (u.Door == permission.DoorFilesRead || u.Door == permission.DoorFilesWrite) {
		target = projectRelative(root, u.Path)
	}
	tail := fmt.Sprintf(" (%s)", u.Message)
	if target == string(u.Door) {
		return fmt.Sprintf("%s was refused %s%s", u.Entry, u.Door, tail)
	}
	head := fmt.Sprintf("%s was refused %s ", u.Entry, u.Door)
	room := max(ExtensionShownChars-utf8.RuneCountInString(head)-utf8.RuneCountInString(tail), refusedTargetChars)
	return head + keepEnd(lineBreaksShown.Replace(target), room) + tail
}

var lineBreaksShown = strings.NewReplacer("\n", `\n`, "\r", `\r`)

func projectRelative(root, p string) string {
	if root == "" {
		return p
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return p
	}
	return rel
}

func keepEnd(s string, room int) string {
	runes := []rune(s)
	if len(runes) <= room {
		return s
	}
	from := len(s) - len(string(runes[len(runes)-room+1:]))
	return "…" + s[AfterHiddenKey(s, from):]
}

func filesLine(entry string, changed int) string {
	if changed == 0 {
		return ""
	}
	if changed == 1 {
		return entry + " changed 1 file"
	}
	return fmt.Sprintf("%s changed %d files", entry, changed)
}

func Seconds(d time.Duration) string { return fmt.Sprintf("%.1f s", d.Seconds()) }

func URLHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return u.Host
}

func RecordedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		cut, _, _ := strings.Cut(raw, "?")
		return cut
	}
	u.User, u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = nil, "", false, "", ""
	return u.String()
}

func (u DoorUse) ForRecord(env []EnvValue, hide func(string) string) DoorUse {
	clean := func(text string) string { return RecordText(HideEnv(strings.ToValidUTF8(hide(text), "�"), env)) }
	out := u
	out.Method, out.Dir, out.URL, out.Message, out.Path, out.Stdin = clean(u.Method), clean(u.Dir), clean(RecordedURL(u.URL)), clean(u.Message), clean(u.Path), clean(u.Stdin)
	out.Net.Host, out.Net.ServerName = clean(u.Net.Host), clean(u.Net.ServerName)
	out.User.Text, out.User.Answer = clean(u.User.Text), clean(u.User.Answer)
	budget := MaxDoorRecord - doorRecordFrame - doorRecordCutMark
	for _, text := range []string{out.Method, out.Dir, out.URL, out.Message, out.Path, out.Stdin, out.Net.Host, out.Net.ServerName, out.User.Text, out.User.Answer} {
		budget -= recordedSize(text)
	}
	if u.Argv != nil {
		out.Argv = make([]string, 0, min(len(u.Argv), MaxDoorRecord))
		for i, a := range u.Argv {
			a = clean(a)
			if budget -= recordedSize(a); budget < 0 {
				out.Argv = append(out.Argv, fmt.Sprintf("… (%d more arguments)", len(u.Argv)-i))
				break
			}
			out.Argv = append(out.Argv, a)
		}
	}
	if u.Files != nil {
		more := u.Files.More
		keep := func(paths []string) []string {
			if paths == nil {
				return nil
			}
			kept := make([]string, 0, len(paths))
			for _, p := range paths {
				p = clean(p)
				if budget < 0 {
					more++
					continue
				}
				if budget -= recordedSize(p); budget < 0 {
					more++
					continue
				}
				kept = append(kept, p)
			}
			return kept
		}
		out.Files = &DoorFiles{
			Read: keep(u.Files.Read), Created: keep(u.Files.Created), Changed: keep(u.Files.Changed),
			Renamed: keep(u.Files.Renamed), Deleted: keep(u.Files.Deleted),
		}
		out.Files.More = more
	}
	return out
}

func recordedSize(text string) int {
	size := len(`"",`)
	for _, r := range text {
		size += recordedRune(r)
	}
	return size
}

func recordedRune(r rune) int {
	switch {
	case r == '"' || r == '\\':
		return len(`\"`)
	case r < 0x20 || r == '<' || r == '>' || r == '&' || r == 0x2028 || r == 0x2029 || r == utf8.RuneError:
		return len(`\u0000`)
	}
	return utf8.RuneLen(r)
}

func HideEnv(text string, env []EnvValue) string {
	for _, v := range env {
		if len(v.Value) >= minHiddenEnvValue {
			text = strings.ReplaceAll(text, v.Value, "[env:"+v.Name+"]")
		}
	}
	return text
}

func RecordText(text string) string {
	size := 0
	for i, r := range text {
		if size += recordedRune(r); size > MaxDoorRecordText {
			return fmt.Sprintf("%s… (%d bytes)", text[:BeforeHiddenKey(text, i)], len(text))
		}
	}
	return text
}

type DoorLine struct {
	Text    string
	Refused bool
}
