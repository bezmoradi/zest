package tui

import (
	"fmt"
	"hash/crc32"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxLinkBytes   = 2000
	endsNoAddress  = ".,;:!?'\"*_~"
	notInAddress   = "<>\"`\\{}|^"
	lastPublicPort = 65535
)

var (
	webAddress = regexp.MustCompile(`(?i)https?://`)
	hostName   = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+(?:[a-z][a-z0-9-]*[a-z0-9])\.?$`)

	localDomains = []string{"localhost", "local", "internal", "intranet", "lan", "home", "corp", "private", "test", "invalid", "arpa"}
)

type webLink struct {
	from, to int
	target   string
}

func webLinks(text string) []webLink {
	var links []webLink
	for at := 0; at < len(text); {
		found := webAddress.FindStringIndex(text[at:])
		if found == nil {
			break
		}
		start, scheme := at+found[0], found[1]-found[0]
		end := start + scheme + addressLength(text[start+scheme:])
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		if target := linkTarget(text[start:end]); target != "" && !isASCIIWord(before) {
			links = append(links, webLink{from: start, to: end, target: target})
		}
		at = end
	}
	return links
}

func addressLink(address string, at int) []webLink {
	target := linkTarget(address)
	if target == "" {
		return nil
	}
	return []webLink{{from: at, to: at + len(address), target: target}}
}

func isASCIIWord(r rune) bool {
	return r < utf8.RuneSelf && isWordByte(byte(r))
}

func addressLength(rest string) int {
	end := strings.IndexFunc(rest, func(r rune) bool { return !addressRune(r) || wrapsAlone(string(r)) })
	if end < 0 {
		end = len(rest)
	}
	unopened := map[byte]int{
		')': strings.Count(rest[:end], ")") - strings.Count(rest[:end], "("),
		']': strings.Count(rest[:end], "]") - strings.Count(rest[:end], "["),
	}
	for end > 0 {
		last := rest[end-1]
		if unopened[last] <= 0 && strings.IndexByte(endsNoAddress, last) < 0 {
			break
		}
		unopened[last]--
		end--
	}
	return end
}

func addressRune(r rune) bool {
	if r < utf8.RuneSelf {
		return r > ' ' && r < 0x7f && !strings.ContainsRune(notInAddress, r)
	}
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r))
}

func linkTarget(address string) string {
	if len(address) > maxLinkBytes || strings.ContainsFunc(address, func(r rune) bool { return !addressRune(r) }) {
		return ""
	}
	scheme := webAddress.FindStringIndex(address)
	if scheme == nil || scheme[0] != 0 {
		return ""
	}
	host := address[scheme[1]:]
	if end := strings.IndexAny(host, "/?#"); end >= 0 {
		host = host[:end]
	}
	if !publicHost(host) {
		return ""
	}
	var b strings.Builder
	for i := range len(address) {
		if c := address[i]; c < utf8.RuneSelf {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func publicHost(host string) bool {
	if addr, err := netip.ParseAddrPort(host); err == nil {
		return publicAddress(addr.Addr())
	}
	if addr, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")); err == nil {
		return publicAddress(addr)
	}
	name, port, hasPort := strings.Cut(strings.ToLower(host), ":")
	if hasPort && !validPort(port) || !hostName.MatchString(name) {
		return false
	}
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	return !slices.Contains(localDomains, labels[len(labels)-1])
}

func validPort(port string) bool {
	n := 0
	for _, c := range []byte(port) {
		if c < '0' || c > '9' || n > lastPublicPort {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n > 0 && n <= lastPublicPort
}

func publicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsGlobalUnicast() && !addr.IsPrivate()
}

func linkID(target string) string {
	return fmt.Sprintf("id=zest-%08x", crc32.ChecksumIEEE([]byte(target)))
}

func (r run) render(text string, at int) string {
	var b strings.Builder
	drawn := 0
	for _, link := range r.links {
		from, to := max(link.from-at, drawn), min(link.to-at, len(text))
		if from >= to {
			continue
		}
		if from > drawn {
			b.WriteString(r.style.Render(text[drawn:from]))
		}
		b.WriteString(r.style.Hyperlink(link.target, linkID(link.target)).Render(text[from:to]))
		drawn = to
	}
	if drawn < len(text) {
		b.WriteString(r.style.Render(text[drawn:]))
	}
	return b.String()
}
