package configs

import (
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	telemetryEnabledKey  = "telemetry.enabled"
	telemetryEndpointKey = "telemetry.endpoint"
	TelemetryHeadersKey  = "telemetry.headers"
	telemetryContentKey  = "telemetry.include_content"
	maxTelemetryURLBytes = 2048
	maxTelemetryHeaders  = 64
	maxHeaderValueBytes  = 8192
	headerNameSigns      = "!#$%&'*+-.^_`|~"
	headerNameCharacters = "letters, digits and " + headerNameSigns
)

type Telemetry struct {
	Off            bool
	Endpoint       string
	Headers        map[string]string
	IncludeContent bool
}

func (t Telemetry) ChangedKeys(old Telemetry) []string {
	var keys []string
	if t.Off != old.Off {
		keys = append(keys, telemetryEnabledKey)
	}
	if t.Endpoint != old.Endpoint {
		keys = append(keys, telemetryEndpointKey)
	}
	if !maps.Equal(t.Headers, old.Headers) {
		keys = append(keys, TelemetryHeadersKey)
	}
	if t.IncludeContent != old.IncludeContent {
		keys = append(keys, telemetryContentKey)
	}
	return keys
}

func (t Telemetry) HeaderNames() []string {
	names := make([]string, 0, len(t.Headers))
	for name := range t.Headers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (d *userDecoder) telemetry(doc map[string]any) error {
	t, err := d.table(doc, "telemetry", "enabled", "endpoint", "headers", "include_content")
	if err != nil || t == nil {
		return err
	}
	enabled, err := d.flag(t, "enabled")
	if err != nil {
		return prefixed(err, "telemetry.")
	}
	d.user.Telemetry.Off = enabled != nil && !*enabled
	endpoint, ok, err := d.text(t, "endpoint")
	if err != nil {
		return prefixed(err, "telemetry.")
	}
	if ok {
		if problem := EndpointProblem(endpoint); problem != "" {
			return d.err("%s %s, got %s", telemetryEndpointKey, problem, Quote(conversation.ShownURL(endpoint)))
		}
		d.user.Telemetry.Endpoint = endpoint
	}
	if raw, ok := t["include_content"]; ok {
		b, isBool := raw.(bool)
		if !isBool {
			return d.err("%s must be true or false, got %s", telemetryContentKey, show(raw))
		}
		d.user.Telemetry.IncludeContent = b
	}
	raw, ok := t["headers"]
	if !ok {
		return nil
	}
	headers, isTable := raw.(map[string]any)
	if !isTable {
		return d.err("%s must be a table of header names and values, such as [telemetry.headers]", TelemetryHeadersKey)
	}
	if len(headers) > maxTelemetryHeaders {
		return d.err("%s may hold at most %d headers, got %d", TelemetryHeadersKey, maxTelemetryHeaders, len(headers))
	}
	d.user.Telemetry.Headers = map[string]string{}
	for _, name := range sortedKeys(headers) {
		if !headerName(name) {
			return d.err("%s: %s isn't an HTTP header name: use %s", TelemetryHeadersKey, Quote(name), headerNameCharacters)
		}
		value, isString := headers[name].(string)
		if !isString {
			return d.err("%s.%s must be a string", TelemetryHeadersKey, name)
		}
		if value == "" || len(value) > maxHeaderValueBytes || strings.ContainsFunc(value, unicode.IsControl) {
			return d.err("%s.%s must be 1 to %d bytes with no control characters", TelemetryHeadersKey, name, maxHeaderValueBytes)
		}
		d.user.Telemetry.Headers[name] = value
	}
	return nil
}

func EndpointProblem(endpoint string) string {
	if endpoint == "" || len(endpoint) > maxTelemetryURLBytes || strings.ContainsFunc(endpoint, unicode.IsControl) {
		return "must be an http or https URL of 1 to 2048 bytes with no control characters"
	}
	u, err := url.Parse(endpoint)
	switch {
	case err != nil && strings.Contains(endpoint, "://"):
		return conversation.UnreadableURL(endpoint)
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return "must be an http or https URL with a host, such as \"https://collector.example.com:4318\""
	case u.User != nil:
		return "must not hold a user name or password: put credentials in [telemetry.headers]"
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return "must not have a query or fragment"
	}
	return ""
}

func headerName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(headerNameSigns, r)) {
			return false
		}
	}
	return true
}

func telemetrySettings(c Config) []Setting {
	endpoint := Setting{Key: telemetryEndpointKey, Value: Quote(c.Telemetry.Endpoint)}
	if c.Telemetry.Endpoint == "" {
		endpoint = Setting{Key: telemetryEndpointKey, Note: "unset: telemetry is off unless OTEL_EXPORTER_OTLP_ENDPOINT is set"}
	}
	headers := Setting{Key: TelemetryHeadersKey, Value: quotedArray(c.Telemetry.HeaderNames()), Note: "names only: values are secrets"}
	if len(c.Telemetry.Headers) == 0 {
		headers = Setting{Key: TelemetryHeadersKey, Note: "unset: OTEL_EXPORTER_OTLP_HEADERS if set"}
	}
	return []Setting{{Key: telemetryEnabledKey, Value: strconv.FormatBool(!c.Telemetry.Off)}, endpoint, headers, {Key: telemetryContentKey, Value: strconv.FormatBool(c.Telemetry.IncludeContent)}}
}
