package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	permission "github.com/bezmoradi/zest/internal/core/permission/domain"
)

type DoorPart string

const (
	DoorPartRequest    DoorPart = "the request is"
	DoorPartBody       DoorPart = "the body is"
	DoorPartAnswer     DoorPart = "the response body is"
	DoorPartSocketData DoorPart = "the data is"
)

func (p DoorPart) most() int {
	switch p {
	case DoorPartRequest:
		return maxDoorRequestBytes
	case DoorPartBody, DoorPartAnswer:
		return MaxDoorHTTPBody
	case DoorPartSocketData:
		return maxDoorNetData
	}
	return 0
}

func (p DoorPart) Fits(size int) *DoorError { return doorFits(string(p), size, p.most()) }

func (p DoorPart) FitsAtLeast(size int) *DoorError {
	if size > p.most() {
		return doorProblem(DoorTooLarge, "%s over %d bytes", p, p.most())
	}
	return nil
}

func doorFits(what string, size, most int) *DoorError {
	if size > most {
		return doorProblem(DoorTooLarge, "%s %d bytes, over %d", what, size, most)
	}
	return nil
}

func doorProblem(code, format string, args ...any) *DoorError {
	return &DoorError{Code: code, Message: fmt.Sprintf(format, args...)}
}

func badRequest(format string, args ...any) *DoorError {
	return doorProblem(DoorBadRequest, format, args...)
}

func DoorTimeout(seconds *int, left time.Duration) (time.Duration, *DoorError) {
	if seconds == nil {
		return left, nil
	}
	if *seconds < minDoorTimeout || *seconds > maxDoorTimeout {
		return 0, badRequest("timeout_seconds is %d; it must be %d to %d", *seconds, minDoorTimeout, maxDoorTimeout)
	}
	return min(time.Duration(*seconds)*time.Second, left), nil
}

func SocketTimeout(milliseconds *int, left time.Duration) (time.Duration, *DoorError) {
	if milliseconds == nil {
		return left, nil
	}
	if *milliseconds < 0 || *milliseconds > maxDoorNetTimeoutMS {
		return 0, badRequest("timeout_ms is %d; it must be 0 to %d", *milliseconds, maxDoorNetTimeoutMS)
	}
	if *milliseconds == 0 {
		return doorNetNoWait, nil
	}
	return min(time.Duration(*milliseconds)*time.Millisecond, left), nil
}

func DoorExecOutput(asked *int) (int, *DoorError) {
	if asked == nil {
		return defaultDoorExecOutput, nil
	}
	if *asked < 1 || *asked > maxDoorExecOutput {
		return 0, badRequest("max_output_bytes is %d; it must be 1 to %d", *asked, maxDoorExecOutput)
	}
	return *asked, nil
}

type DoorModelAsk struct {
	System    *string
	Messages  []DoorModelAskMessage
	MaxTokens *int
}

type DoorModelAskMessage struct {
	Role *string
	Text *string
}

func (a DoorModelAsk) Model() (DoorModel, *DoorError) {
	if len(a.Messages) == 0 {
		return DoorModel{}, badRequest("messages needs at least one message")
	}
	if a.MaxTokens == nil || *a.MaxTokens < 1 || *a.MaxTokens > maxDoorModelTokens {
		return DoorModel{}, badRequest("max_tokens must be 1 to %d", maxDoorModelTokens)
	}
	m := DoorModel{MaxTokens: *a.MaxTokens}
	if a.System != nil {
		m.System = *a.System
	}
	size := len(m.System)
	for i, asked := range a.Messages {
		want := DoorModelUser
		if i%2 == 1 {
			want = DoorModelAssistant
		}
		if asked.Role == nil || asked.Text == nil {
			return DoorModel{}, badRequest("message %d needs role and text", i+1)
		}
		if *asked.Role != want {
			return DoorModel{}, badRequest("message %d has role %q; messages alternate user and assistant, starting with user", i+1, *asked.Role)
		}
		size += len(*asked.Text)
		m.Messages = append(m.Messages, DoorModelMessage{Role: want, Text: *asked.Text})
	}
	if problem := doorFits("the system and messages are", size, maxDoorModelBytes); problem != nil {
		return DoorModel{}, problem
	}
	return m, nil
}

func (r *DoorRequest) ModelCall() *DoorRefusal {
	if r.modelCalls >= maxDoorModelCalls {
		return r.Refuse(*doorProblem(DoorLimit, "this request already made %d model calls", maxDoorModelCalls))
	}
	if over := r.Operation(); over != nil {
		return over
	}
	r.modelCalls++
	return nil
}

func DoorText(name string, text *string) (string, *DoorError) {
	if text == nil {
		return "", badRequest("%s is required", name)
	}
	if problem := doorFits(name+" is", len(*text), maxDoorShowBytes); problem != nil {
		return "", problem
	}
	line, _, _ := strings.Cut(strings.TrimSpace(*text), "\n")
	if line = strings.TrimSpace(line); line == "" {
		return "", badRequest("%s must have some text on its first line", name)
	}
	return line, nil
}

func DoorQuestion(entry string, question *string, choices *[]string) (UserQuestion, *DoorError) {
	text, problem := DoorText("question", question)
	if problem != nil {
		return UserQuestion{}, problem
	}
	q := UserQuestion{Entry: entry, Question: text}
	if choices == nil {
		return q, nil
	}
	if len(*choices) == 0 || len(*choices) > maxDoorChoices {
		return UserQuestion{}, badRequest("choices must have 1 to %d entries, or be left out for a free-text answer", maxDoorChoices)
	}
	for _, asked := range *choices {
		choice, problem := DoorText("each choice", &asked)
		if problem != nil {
			return UserQuestion{}, problem
		}
		q.Choices = append(q.Choices, permission.QuestionChoice{Text: choice})
	}
	return q, nil
}

func (f *DoorFiles) Keep(list *[]string, path string) {
	if slices.Contains(*list, path) {
		return
	}
	if len(f.Read)+f.Changes() >= maxDoorFilePaths {
		f.More++
		return
	}
	*list = append(*list, path)
}

func StateHasRoom(used, more int64) bool { return more <= 0 || used <= stateCapBytes-more }

func CheckToolText(text string) error {
	if n := len(text); n > FilterOutputCap {
		return &RunError{Reason: ReasonTooLong, Detail: "its result is " + ByteCount(n) + ", over " + ByteCount(FilterOutputCap)}
	}
	return nil
}

func WebMethod(method string, token bool) *DoorError {
	if len(method) > maxDoorHTTPMethod || !token {
		return badRequest("the method must be an HTTP token of at most %d characters", maxDoorHTTPMethod)
	}
	return nil
}

func WebHeaders(headers [][]string) *DoorError {
	size := 0
	for _, header := range headers {
		for _, part := range header {
			size += len(part)
		}
	}
	return doorFits("the headers are", size, MaxDoorHTTPHeaders)
}

func SocketRead(maxBytes *int) (int, *DoorError) {
	if maxBytes == nil || *maxBytes < 1 || *maxBytes > maxDoorNetData {
		return 0, badRequest("max_bytes must be 1 to %d", maxDoorNetData)
	}
	return *maxBytes, nil
}

type SocketTLS struct {
	ServerName     *string
	CAPEM          *string
	ALPN           *[]string
	CertificatePEM *string
	KeyPEM         *string
}

func (t SocketTLS) Client() *DoorError {
	if t.CertificatePEM != nil || t.KeyPEM != nil {
		return badRequest("certificate_pem and key_pem are for a listener")
	}
	if problem := t.protocols(); problem != nil {
		return problem
	}
	return pemFits("ca_pem", t.CAPEM)
}

func (t SocketTLS) Server() *DoorError {
	if t.ServerName != nil || t.CAPEM != nil {
		return badRequest("server_name and ca_pem are for a connection")
	}
	if problem := pemFits("certificate_pem", t.CertificatePEM); problem != nil {
		return problem
	}
	if problem := pemFits("key_pem", t.KeyPEM); problem != nil {
		return problem
	}
	if t.CertificatePEM == nil || t.KeyPEM == nil {
		return badRequest("a tls listener needs certificate_pem and key_pem")
	}
	return t.protocols()
}

func (t SocketTLS) protocols() *DoorError {
	if t.ALPN != nil && len(*t.ALPN) > maxDoorNetALPN {
		return badRequest("alpn names %d protocols; at most %d", len(*t.ALPN), maxDoorNetALPN)
	}
	return nil
}

func pemFits(name string, pem *string) *DoorError {
	if pem == nil {
		return nil
	}
	return doorFits(name+" is", len(*pem), maxDoorNetPEM)
}
