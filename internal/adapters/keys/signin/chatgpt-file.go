package signin

import (
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
)

const (
	ChatGPTFile   = "chatgpt-login.json"
	fileLabel     = "the ChatGPT sign-in file"
	fileSchema    = 1
	maxFileBytes  = 64 << 10
	hostURNPrefix = "urn:uuid:"
)

type login struct {
	SchemaVersion int       `json:"schema_version"`
	HostID        string    `json:"host_id"`
	Issuer        string    `json:"issuer,omitzero"`
	ClientID      string    `json:"client_id,omitzero"`
	Subject       string    `json:"subject,omitzero"`
	Email         string    `json:"email,omitzero"`
	PlanDeclined  bool      `json:"plan_declined,omitzero"`
	AccessToken   string    `json:"access_token,omitzero"`
	RefreshToken  string    `json:"refresh_token,omitzero"`
	Expires       time.Time `json:"expires,omitzero"`
}

func (l login) registered(issuer string) bool {
	return l.ClientID != "" && l.Subject != "" && l.Issuer == issuer
}

func (l login) signedIn() bool {
	return l.RefreshToken != "" && l.AccessToken != ""
}

func (l login) withoutTokens() login {
	l.AccessToken, l.RefreshToken, l.Expires = "", "", time.Time{}
	return l
}

func newFile(dir string) *privatefile.File {
	return privatefile.New(filepath.Join(dir, ChatGPTFile), fileLabel, privatefile.Limit{Bytes: maxFileBytes, Words: "64 KiB"})
}

func (a *ChatGPT) decode(data []byte, found bool) (login, error) {
	if !found {
		return login{}, nil
	}
	var l login
	if err := json.Unmarshal(data, &l, json.RejectUnknownMembers(true)); err != nil {
		return login{}, fmt.Errorf("%s %s can't be read; delete it and sign in again: it isn't the JSON Zest writes", fileLabel, a.file.Path())
	}
	if l.SchemaVersion != fileSchema {
		return login{}, fmt.Errorf("%s %s has schema_version %d, and this Zest reads only %d; delete it and sign in again", fileLabel, a.file.Path(), l.SchemaVersion, fileSchema)
	}
	return l, nil
}

func encode(l login) ([]byte, error) {
	l.SchemaVersion = fileSchema
	data, err := json.Marshal(l, jsontext.WithIndent("  "))
	if err != nil {
		return nil, fmt.Errorf("writing %s: %w", fileLabel, err)
	}
	return append(data, '\n'), nil
}

func (a *ChatGPT) read() (login, error) {
	data, found, err := a.file.Read()
	if err != nil {
		return login{}, err
	}
	return a.decode(data, found)
}

func (a *ChatGPT) update(ctx context.Context, change func(l login) (login, bool, error)) error {
	return a.file.Update(ctx, func(data []byte, found bool) ([]byte, error) {
		l, err := a.decode(data, found)
		if err != nil {
			return nil, err
		}
		changed, write, err := change(l)
		if err != nil || !write {
			return nil, err
		}
		return encode(changed)
	})
}

func newHostID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("making this computer's sign-in ID: %w", err)
	}
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%s%x-%x-%x-%x-%x", hostURNPrefix, id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}
