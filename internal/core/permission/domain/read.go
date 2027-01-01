package domain

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	HardLinkReason        = "more than one hard link, so it may be a file outside the project under another name"
	readHardLinkWhere     = "more than one hard link, may be outside the project"
	readSecretDescription = "inside the project, secret-looking name"
	gitFolderName         = ".git"
	gitConfigName         = "config"
	procFolderName        = "proc"
	procTaskFolderName    = "task"
	procEnvironName       = "environ"
	savedOutputSuffix     = ".txt"

	ZestFoldersDetail = "in Zest's own config and state folders"
)

var secretNames = []string{
	".env", ".envrc", ".netrc", ".npmrc", ".pypirc", ".pgpass", ".git-credentials", ".htpasswd",
	"credentials", "credentials.json", "credentials.db", "credentials.toml", "credentials.tfrc.json", "kubeconfig",
	".vault-token", "accesstokens.json", "application_default_credentials.json", "msal_token_cache.json", "service-account.json",
}

var secretPrefixes = []string{".env.", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"}

var secretSuffixes = []string{
	".pem", ".key", ".env", ".p12", ".pfx", ".jks", ".keystore", ".tfstate", ".tfstate.backup", ".tfvars", ".kdbx", ".ovpn",
}

var exampleNames = []string{".env.example", ".env.sample", ".env.template"}

var secretFolders = []string{".ssh", ".gnupg"}

var secretPairs = [][2]string{
	{".docker", "config.json"},
	{".kube", "config"},
	{".aws", "config"},
	{"gh", "hosts.yml"},
	{".codex", "auth.json"},
}

func SecretName(path string) bool {
	parts := foldedParts(path)
	return secretFileName(parts[len(parts)-1]) || secretPlace(parts)
}

func SecretToRead(path string) bool {
	parts := foldedParts(path)
	return (secretFileName(parts[len(parts)-1]) && !exampleName(filepath.Base(path))) || secretPlace(parts)
}

func exampleName(name string) bool {
	return slices.ContainsFunc(exampleNames, func(example string) bool { return strings.EqualFold(name, example) })
}

func foldedParts(path string) []string {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(path)), "/")
	for i := range parts {
		parts[i] = FoldName(parts[i])
	}
	return parts
}

func secretFileName(name string) bool {
	return slices.Contains(secretNames, name) ||
		slices.ContainsFunc(secretPrefixes, func(prefix string) bool { return strings.HasPrefix(name, prefix) }) ||
		slices.ContainsFunc(secretSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

func secretPlace(parts []string) bool {
	if processEnviron(parts) {
		return true
	}
	name, folders := parts[len(parts)-1], parts[:len(parts)-1]
	if slices.ContainsFunc(folders, func(f string) bool { return slices.Contains(secretFolders, f) }) {
		return true
	}
	if name == gitConfigName && slices.Contains(folders, gitFolderName) {
		return true
	}
	return len(folders) > 0 && slices.Contains(secretPairs, [2]string{folders[len(folders)-1], name})
}

func processEnviron(parts []string) bool {
	switch {
	case len(parts) == 4:
	case len(parts) == 6 && parts[3] == procTaskFolderName:
	default:
		return false
	}
	return parts[0] == "" && parts[1] == procFolderName && parts[len(parts)-1] == procEnvironName
}

func ReadLocation(inside bool, path, real string) Location {
	switch {
	case !inside:
		return LocationOutside
	case SecretToRead(path) || SecretToRead(real):
		return LocationProtected
	}
	return LocationInside
}

func (r FileRead) RunsWithoutAsking() bool {
	return r.Location == LocationInside && !r.Secret()
}

func (r FileRead) Secret() bool {
	return SecretToRead(r.Path) || SecretToRead(r.Real)
}

func (r FileRead) SavedOutputOf(folder string) bool {
	return SavedOutputIn(folder, r.Real)
}

func SavedOutputIn(folder, real string) bool {
	return folder != "" && filepath.Dir(real) == folder && filepath.Ext(real) == savedOutputSuffix
}

func (r FileRead) OldChatOf(folder string) bool {
	return OldChatIn(folder, r.Real)
}

func OldChatIn(folder, real string) bool {
	return folder != "" && (real == folder || filepath.Dir(real) == folder)
}

func (r FileRead) Where() string {
	switch {
	case r.HardLinked:
		return readHardLinkWhere
	case r.Location == LocationProtected:
		return readSecretDescription
	}
	return r.Location.Describe()
}

func (r FileRead) Range() string {
	first := max(r.Offset, 1)
	switch {
	case r.Limit > 0:
		return "lines " + strconv.Itoa(first) + "-" + strconv.Itoa(first+r.Limit-1)
	case r.Offset > 1:
		return "from line " + strconv.Itoa(first)
	}
	return "from the start"
}
