package configs

import (
	"net/url"
	"strings"
)

var proxyVariables = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy"}

func CheckProxy(getenv func(string) string) error {
	for _, name := range proxyVariables {
		if value := getenv(name); value != "" && !readableProxy(value) {
			return &EnvironmentError{Problem: name + " isn't a proxy address Zest can read, so nothing was sent; set it to one such as http://proxy.example.com:3128, or unset it"}
		}
	}
	return nil
}

func readableProxy(value string) bool {
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	proxy, err := url.Parse(value)
	return err == nil && proxy.Scheme != "" && proxy.Host != ""
}
