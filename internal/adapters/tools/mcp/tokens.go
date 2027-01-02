package mcp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"

	"github.com/bezmoradi/zest/internal/adapters/privatefile"
	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	TokenFileName      = "mcp-tokens.json"
	tokenSchemaVersion = 1
)

type Credentials struct {
	URL          string
	ClientID     string
	ClientSecret string
	TokenURL     string
	Resource     string
	AuthStyle    oauth2.AuthStyle
	Token        *oauth2.Token
}

func (c Credentials) renewed(ctx context.Context) (*oauth2.Token, error) {
	if c.Token.RefreshToken == "" {
		return nil, errors.New("the server gave no refresh token")
	}
	renewal := clientcredentials.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		TokenURL:     c.TokenURL,
		AuthStyle:    c.AuthStyle,
		EndpointParams: url.Values{
			"grant_type":    {"refresh_token"},
			"refresh_token": {c.Token.RefreshToken},
			"resource":      {c.Resource},
		},
	}
	return renewal.Token(ctx)
}

type wireTokenFile struct {
	SchemaVersion int                   `json:"schema_version"`
	Servers       map[string]wireSignIn `json:"servers"`
}

type wireSignIn struct {
	URL          string `json:"url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitzero"`
	TokenURL     string `json:"token_url"`
	Resource     string `json:"resource"`
	AuthStyle    int    `json:"auth_style,omitzero"`
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type,omitzero"`
	RefreshToken string `json:"refresh_token,omitzero"`
	Expiry       string `json:"expiry,omitzero"`
}

type TokenFile struct {
	file *privatefile.File
}

func NewTokenFile(dir string) *TokenFile {
	return &TokenFile{file: privatefile.New(filepath.Join(dir, TokenFileName), "the MCP token file", privatefile.Limit{Bytes: 1 << 20, Words: "1 MiB"})}
}

func (f *TokenFile) Path() string {
	return f.file.Path()
}

func (f *TokenFile) Load(server, address string) (Credentials, bool, error) {
	data, found, err := f.file.Read()
	if err != nil {
		return Credentials{}, false, err
	}
	file, err := f.decode(data, found)
	if err != nil {
		return Credentials{}, false, err
	}
	w, ok := file.Servers[server]
	if !ok || w.URL != address {
		return Credentials{}, false, nil
	}
	creds, err := w.credentials()
	if err != nil {
		return Credentials{}, false, f.unusable(server, err)
	}
	return creds, true, nil
}

func (f *TokenFile) unusable(server string, err error) error {
	return conversation.OwnErrorf("the MCP token file %s: server %s: %w; `zest mcp login %s` signs in again", f.Path(), server, err, server)
}

func (f *TokenFile) Check(ctx context.Context) error {
	_, err := f.update(ctx, func(*wireTokenFile) bool { return false })
	return err
}

func (f *TokenFile) Save(ctx context.Context, server string, creds Credentials) error {
	_, err := f.update(ctx, func(file *wireTokenFile) bool {
		file.Servers[server] = wireFrom(creds)
		return true
	})
	return err
}

func (f *TokenFile) Renew(ctx context.Context, server, address string, renew func(Credentials) *oauth2.Token) (*oauth2.Token, error) {
	var tok *oauth2.Token
	var readErr error
	_, err := f.update(ctx, func(file *wireTokenFile) bool {
		w, ok := file.Servers[server]
		if !ok || w.URL != address {
			readErr = conversation.OwnErrorf("its sign-in is no longer in %s; `zest mcp login %s` signs in again", f.Path(), server)
			return false
		}
		creds, err := w.credentials()
		if err != nil {
			readErr = f.unusable(server, err)
			return false
		}
		tok = renew(creds)
		if tok == nil || tok == creds.Token {
			return false
		}
		creds.Token = tok
		file.Servers[server] = wireFrom(creds)
		return true
	})
	if err = errors.Join(err, readErr); err != nil {
		return nil, err
	}
	return tok, nil
}

func (f *TokenFile) Remove(ctx context.Context, server string) (bool, error) {
	return f.update(ctx, func(file *wireTokenFile) bool {
		_, found := file.Servers[server]
		delete(file.Servers, server)
		return found
	})
}

func (f *TokenFile) update(ctx context.Context, change func(*wireTokenFile) bool) (changed bool, err error) {
	err = f.file.Update(ctx, func(data []byte, found bool) ([]byte, error) {
		file, err := f.decode(data, found)
		if err != nil {
			return nil, err
		}
		if !change(&file) {
			return nil, nil
		}
		encoded, err := json.Marshal(file, json.Deterministic(true))
		if err != nil {
			return nil, fmt.Errorf("encoding the MCP token file: %w", err)
		}
		changed = true
		return append(encoded, '\n'), nil
	})
	return changed, err
}

func (f *TokenFile) decode(data []byte, found bool) (wireTokenFile, error) {
	if !found {
		return wireTokenFile{SchemaVersion: tokenSchemaVersion, Servers: map[string]wireSignIn{}}, nil
	}
	var w wireTokenFile
	if err := json.Unmarshal(data, &w, json.RejectUnknownMembers(true)); err != nil {
		return wireTokenFile{}, conversation.OwnErrorf("the MCP token file %s is damaged: %w; delete it, then sign in again with `zest mcp login <server>` for each server you use", f.Path(), err)
	}
	if w.SchemaVersion != tokenSchemaVersion {
		return wireTokenFile{}, fmt.Errorf("the MCP token file %s has schema_version %d; this Zest reads only %d", f.Path(), w.SchemaVersion, tokenSchemaVersion)
	}
	if w.Servers == nil {
		w.Servers = map[string]wireSignIn{}
	}
	return w, nil
}

func wireFrom(c Credentials) wireSignIn {
	w := wireSignIn{
		URL:          c.URL,
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		TokenURL:     c.TokenURL,
		Resource:     c.Resource,
		AuthStyle:    int(c.AuthStyle),
		AccessToken:  c.Token.AccessToken,
		TokenType:    c.Token.TokenType,
		RefreshToken: c.Token.RefreshToken,
	}
	if !c.Token.Expiry.IsZero() {
		w.Expiry = c.Token.Expiry.UTC().Format(time.RFC3339Nano)
	}
	return w
}

func (w wireSignIn) credentials() (Credentials, error) {
	if w.URL == "" || w.ClientID == "" || w.TokenURL == "" || w.Resource == "" || w.AccessToken == "" {
		return Credentials{}, errors.New("an entry without its url, client_id, token_url, resource or access_token")
	}
	tok := &oauth2.Token{AccessToken: w.AccessToken, TokenType: w.TokenType, RefreshToken: w.RefreshToken}
	if w.Expiry != "" {
		expiry, err := time.Parse(time.RFC3339Nano, w.Expiry)
		if err != nil {
			return Credentials{}, fmt.Errorf("its expiry: %w", err)
		}
		tok.Expiry = expiry
	}
	return Credentials{
		URL:          w.URL,
		ClientID:     w.ClientID,
		ClientSecret: w.ClientSecret,
		TokenURL:     w.TokenURL,
		Resource:     w.Resource,
		AuthStyle:    oauth2.AuthStyle(w.AuthStyle),
		Token:        tok,
	}, nil
}
