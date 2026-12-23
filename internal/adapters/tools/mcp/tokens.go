package mcp

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	TokenFileName      = "mcp-tokens.json"
	tokenSchemaVersion = 1
	maxTokenFileBytes  = 1 << 20
	privateMode        = 0o600
	lockWait           = 10 * time.Second
	lockPoll           = 50 * time.Millisecond
)

type Credentials struct {
	URL          string
	ClientID     string
	ClientSecret string
	TokenURL     string
	Resource     string
	AuthStyle    oauth2.AuthStyle
	Scopes       []string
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
	URL          string   `json:"url"`
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret,omitzero"`
	TokenURL     string   `json:"token_url"`
	Resource     string   `json:"resource"`
	AuthStyle    int      `json:"auth_style,omitzero"`
	Scopes       []string `json:"scopes,omitzero"`
	AccessToken  string   `json:"access_token"`
	TokenType    string   `json:"token_type,omitzero"`
	RefreshToken string   `json:"refresh_token,omitzero"`
	Expiry       string   `json:"expiry,omitzero"`
}

type TokenFile struct {
	path string
}

func NewTokenFile(dir string) *TokenFile {
	return &TokenFile{path: filepath.Join(dir, TokenFileName)}
}

func (f *TokenFile) Path() string {
	return f.path
}

func (f *TokenFile) Load(server, address string) (Credentials, bool, error) {
	file, err := f.read()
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
	return fmt.Errorf("the MCP token file %s: server %s: %w; zest mcp login %s signs in again", f.path, server, err, server)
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
			readErr = fmt.Errorf("its sign-in is no longer in %s; zest mcp login %s signs in again", f.path, server)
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

func (f *TokenFile) update(ctx context.Context, change func(*wireTokenFile) bool) (_ bool, err error) {
	dir := filepath.Dir(f.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, fmt.Errorf("creating the folder for the MCP token file: %w", err)
	}
	unlock, err := lock(ctx, f.path+".lock")
	if err != nil {
		return false, err
	}
	defer func() {
		if uerr := unlock(); uerr != nil {
			err = errors.Join(err, uerr)
		}
	}()
	if err := removeTokenLeftovers(f.path); err != nil {
		return false, err
	}
	file, err := f.read()
	if err != nil {
		return false, err
	}
	if !change(&file) {
		return false, nil
	}
	data, err := json.Marshal(file, json.Deterministic(true))
	if err != nil {
		return false, fmt.Errorf("encoding the MCP token file: %w", err)
	}
	return true, writePrivate(f.path, append(data, '\n'))
}

func (f *TokenFile) read() (_ wireTokenFile, err error) {
	empty := wireTokenFile{SchemaVersion: tokenSchemaVersion, Servers: map[string]wireSignIn{}}
	file, err := os.OpenFile(f.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return empty, nil
	case errors.Is(err, syscall.ELOOP):
		return wireTokenFile{}, fmt.Errorf("the MCP token file %s is a symbolic link; Zest reads only a regular file", f.path)
	case err != nil:
		return wireTokenFile{}, fmt.Errorf("reading the MCP token file: %w", err)
	}
	defer func() {
		if cerr := file.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the MCP token file: %w", cerr))
		}
	}()
	if err := checkPrivate(f.path, file); err != nil {
		return wireTokenFile{}, err
	}
	data, err := io.ReadAll(io.LimitReader(file, maxTokenFileBytes+1))
	if err != nil {
		return wireTokenFile{}, fmt.Errorf("reading the MCP token file: %w", err)
	}
	if len(data) > maxTokenFileBytes {
		return wireTokenFile{}, fmt.Errorf("the MCP token file %s is larger than 1 MiB", f.path)
	}
	var w wireTokenFile
	if err := json.Unmarshal(data, &w, json.RejectUnknownMembers(true)); err != nil {
		return wireTokenFile{}, fmt.Errorf("the MCP token file %s is damaged: %w; delete it, then sign in again with zest mcp login <server> for each server you use", f.path, err)
	}
	if w.SchemaVersion != tokenSchemaVersion {
		return wireTokenFile{}, fmt.Errorf("the MCP token file %s has schema_version %d; this Zest reads only %d", f.path, w.SchemaVersion, tokenSchemaVersion)
	}
	if w.Servers == nil {
		w.Servers = map[string]wireSignIn{}
	}
	return w, nil
}

func checkPrivate(path string, file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("reading the MCP token file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("the MCP token file %s is not a regular file", path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("can't tell who owns the MCP token file %s", path)
	}
	if uid := os.Getuid(); int64(stat.Uid) != int64(uid) {
		return fmt.Errorf("the MCP token file %s belongs to user ID %d, not to you (user ID %d)", path, stat.Uid, uid)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("the MCP token file %s can be read or changed by other users (mode %04o); chmod 600 makes it private", path, perm)
	}
	return nil
}

func tokenTempPattern(path string) string {
	return "." + filepath.Base(path) + ".tmp-*"
}

func removeTokenLeftovers(path string) error {
	dir := filepath.Dir(path)
	names, err := fs.Glob(os.DirFS(dir), tokenTempPattern(path))
	if err != nil {
		return fmt.Errorf("looking for leftover copies of the MCP token file: %w", err)
	}
	for _, name := range names {
		name = filepath.Join(dir, name)
		info, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("checking a leftover copy of the MCP token file: %w", err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if err := removeTokenCopy(name); err != nil {
			return err
		}
	}
	return nil
}

func writePrivate(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, tokenTempPattern(path))
	if err != nil {
		return fmt.Errorf("writing the MCP token file: %w", err)
	}
	name := tmp.Name()
	werr := fillTokens(tmp, data)
	if cerr := tmp.Close(); cerr != nil {
		werr = errors.Join(werr, cerr)
	}
	if werr == nil {
		werr = os.Rename(name, path)
	}
	if werr != nil {
		return errors.Join(fmt.Errorf("writing the MCP token file: %w", werr), removeTokenCopy(name))
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("the MCP token file was written, but opening its folder to sync it failed: %w", err)
	}
	serr := d.Sync()
	if serr != nil {
		serr = fmt.Errorf("the MCP token file was written, but syncing its folder failed: %w", serr)
	}
	if cerr := d.Close(); cerr != nil {
		serr = errors.Join(serr, fmt.Errorf("closing the folder of the MCP token file: %w", cerr))
	}
	return serr
}

func fillTokens(tmp *os.File, data []byte) error {
	if err := tmp.Chmod(privateMode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	return tmp.Sync()
}

func removeTokenCopy(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("removing the unfinished copy of the MCP token file %s: %w", name, err)
	}
	return nil
}

func lock(ctx context.Context, path string) (func() error, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, privateMode)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file %s: %w", path, err)
	}
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() error { return closeTokenLock(f, path) }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			return nil, errors.Join(fmt.Errorf("locking %s: %w", path, err), closeTokenLock(f, path))
		}
		if time.Now().After(deadline) {
			return nil, errors.Join(fmt.Errorf("%s is locked by another Zest and was still locked after %s", path, lockWait), closeTokenLock(f, path))
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(fmt.Errorf("waiting for %s, which another Zest has locked: %w", path, ctx.Err()), closeTokenLock(f, path))
		case <-time.After(lockPoll):
		}
	}
}

func closeTokenLock(f *os.File, path string) error {
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing the lock file %s, which releases it: %w", path, err)
	}
	return nil
}

func wireFrom(c Credentials) wireSignIn {
	w := wireSignIn{
		URL:          c.URL,
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		TokenURL:     c.TokenURL,
		Resource:     c.Resource,
		AuthStyle:    int(c.AuthStyle),
		Scopes:       c.Scopes,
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
		Scopes:       w.Scopes,
		Token:        tok,
	}, nil
}
