package configs

import (
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
)

var (
	proxyVariables = [][]string{{"HTTPS_PROXY", "https_proxy"}, {"HTTP_PROXY", "http_proxy"}}
	proxySchemes   = []string{"http", "https", "socks5", "socks5h"}
)

func CheckProxy(getenv func(string) string) error {
	for _, names := range proxyVariables {
		used := slices.IndexFunc(names, func(name string) bool { return getenv(name) != "" })
		if used < 0 {
			continue
		}
		if problem := proxyProblem(getenv(names[used])); problem != "" {
			return &EnvironmentError{Problem: names[used] + " " + problem + ", so nothing was sent; set it to an http, https, socks5 or socks5h address such as http://proxy.example.com:3128, or unset it"}
		}
	}
	return nil
}

func Proxy(req *http.Request) (*url.URL, error) {
	if err := CheckProxy(os.Getenv); err != nil {
		return nil, err
	}
	return http.ProxyFromEnvironment(req)
}

const (
	unreadableProxy  = "isn't a proxy address Zest can read"
	unsupportedProxy = "names a kind of proxy Zest doesn't support"
)

func proxyProblem(value string) string {
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	proxy, err := url.Parse(value)
	switch {
	case err != nil:
		return unreadableProxy
	case !slices.Contains(proxySchemes, proxy.Scheme):
		return unsupportedProxy
	case proxy.Hostname() == "", proxy.Path != "" && proxy.Path != "/", strings.ContainsAny(value, "?#"):
		return unreadableProxy
	case proxy.Port() == "":
		return ""
	}
	if port, err := strconv.ParseUint(proxy.Port(), 10, 16); err != nil || port == 0 {
		return unreadableProxy
	}
	return ""
}
