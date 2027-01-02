package domain

import (
	"slices"
	"strings"
)

const versionMarks = "0123456789.-"

var (
	trashPrograms = []string{"trash", "trash-put", "rmtrash"}
	deleters      = append([]string{"rm", "rmdir", "unlink", "shred", "srm"}, trashPrograms...)

	fileChangers = []string{
		".", "7z", "7za", "7zr", "7zz", "autopep8", "awk", "aws", "az", "base64", "black", "brotli", "bsdtar", "bun", "bundle", "bunx", "bunzip2", "bzip2", "cargo",
		"chgrp", "chmod", "chown", "clang-format", "compress", "cp", "cpio", "curl", "dd", "deno", "direnv", "ditto", "docker", "dos2unix", "ed", "emacs", "ex",
		"ftp", "gcloud", "gh", "gpg", "gpg2", "gsutil", "gunzip", "gzip", "helm", "install", "isort", "java", "kubectl", "lbunzip2", "lbzip2", "lftp", "link",
		"ln", "lrunzip", "lrz", "lrzcat", "lrzip", "lrzuntar", "lua", "luajit", "lunzip", "lz4", "lzip", "lzma", "lzop", "mac2unix", "mkfs", "mv", "nc", "ncat",
		"netcat", "node", "nodejs", "npm", "npx", "nvim", "openssl", "osascript", "p7zip", "patch", "pax", "pbzip2", "perl", "php", "pigz", "pipenv", "pipx",
		"pixz", "plutil", "plzip", "pnpm", "pnpx", "poetry", "pzstd", "python", "python3", "rar", "rclone", "rm", "rmdir", "rmtrash", "rsync", "ruby", "ruff",
		"scp", "script", "sed", "sftp", "shfmt", "shred", "shuf", "socat", "sort", "source", "sponge", "sqlite3", "srm", "ssh", "strace", "tar", "tee", "telnet",
		"terraform", "time", "tofu", "touch", "trash", "trash-put", "truncate", "uncompress", "uniq", "unix2dos", "unix2mac", "unlink", "unlz4", "unlzma", "unpigz",
		"unrar", "unxz", "unzip", "unzstd", "uv", "uvx", "vi", "vim", "wget", "xxd", "xz", "yapf", "yarn", "zip", "zstd", "zstdmt",
	}
)

func changesFiles(name string) bool {
	return strings.HasPrefix(name, "mkfs") || slices.Contains(fileChangers, name) || slices.Contains(fileChangers, strings.TrimRight(name, versionMarks))
}

func Deletes(words []string) bool {
	program := ProgramKey(words[0])
	switch {
	case slices.Contains(deleters, program), slices.Contains(deleters, desktopCommand(words)):
		return true
	case program == "git" && len(words) > 1 && words[1] == "clean":
		return true
	case program == "git" && len(words) > 2 && words[1] == "reset" && slices.Contains(words[2:], "--hard"):
		return true
	}
	return program == "find" && slices.Contains(words[1:], "-delete")
}

func (e Entry) OpensFileChanger() bool {
	return e.Prefix && slices.ContainsFunc(Reach(nil, Call{Words: e.Words}).Words(), func(words []string) bool {
		name := ProgramKey(words[0])
		return changesFiles(name) && !slices.ContainsFunc(words[1:], func(word string) bool { return !strings.HasPrefix(word, "-") && word != commandWrappers[name].verb })
	})
}
