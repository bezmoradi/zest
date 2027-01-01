package responses

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"slices"
	"strconv"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	mostTokens     = domain.MostContextTokens
	mostWholeFloat = 1 << 53
	tokensPerPrice = 1_000_000
	microUSDPerUSD = 1_000_000

	dearestMicroUSD = 1_000_000_000 * microUSDPerUSD
)

var allEfforts = []string{"low", "medium", "high", "xhigh", "max"}

type Model struct {
	ID           string
	name         string
	window       int64
	longest      int64
	efforts      []string
	namesEfforts bool
	tools        domain.ToolUse
	vision       bool
	noGIF        bool
	notice       string
	pricing      pricing
}

type pricing struct {
	known   bool
	assumed bool
	unsaid  bool
	price
	longOver       int64
	longPrompt     price
	searchMicroUSD int64
}

type price struct {
	input, cached, written, output int64
}

func (p price) total() int64 {
	return p.input + p.output
}

func (m Model) longestAnswer(asked int) int {
	if m.longest > 0 {
		return int(min(int64(asked), m.longest))
	}
	return asked
}

func (p pricing) free() bool {
	return p.known && !p.assumed && domain.FreeModel(p.input, p.output)
}

func (p pricing) of(model string, u domain.Usage) domain.Usage {
	u.InputTokens = max(u.InputTokens, 0)
	u.OutputTokens = max(u.OutputTokens, 0)
	u.CacheReadTokens = max(u.CacheReadTokens, 0)
	u.CacheWrite5mTokens = max(u.CacheWrite5mTokens, 0)
	if p.unsaid {
		u.CostUnknown = true
		return u
	}
	if !p.known {
		u.CostUnknown, u.UnpricedModel = true, model
		return u
	}
	if p.assumed {
		u.PriceAssumed, u.UnpricedModel = true, model
	}
	rates := p.price
	if p.longOver > 0 && u.InputTokens+u.CacheWrite5mTokens+u.CacheReadTokens > p.longOver {
		rates = p.longPrompt
	}
	var total float64
	for _, part := range [][2]int64{{u.InputTokens, rates.input}, {u.CacheWrite5mTokens, rates.written}, {u.CacheReadTokens, rates.cached}, {u.OutputTokens, rates.output}} {
		total += float64(part[0]) * float64(part[1]) / tokensPerPrice
	}
	u.CostMicroUSD = wholeMicroUSD(total)
	return u
}

func wholeMicroUSD(amount float64) int64 {
	return int64(min(max(math.Ceil(amount), 0), dearestMicroUSD))
}

type listedUSD string

func (l *listedUSD) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*l = listedUSD(text)
		return nil
	}
	*l = listedUSD(data)
	return nil
}

type count int64

func (c *count) UnmarshalJSON(data []byte) error {
	if n, ok := numberIn(data); ok && n == math.Trunc(n) && math.Abs(n) <= mostTokens {
		*c = count(n)
	}
	return nil
}

type byteCount int64

func (b *byteCount) UnmarshalJSON(data []byte) error {
	if n, ok := numberIn(data); ok && n == math.Trunc(n) && math.Abs(n) <= mostWholeFloat {
		*b = byteCount(n)
	}
	return nil
}

func numberIn(data []byte) (float64, bool) {
	var text listedUSD
	if text.UnmarshalJSON(data) != nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(string(text), 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

type toldUSD struct {
	usd  float64
	told bool
}

func (t *toldUSD) UnmarshalJSON(data []byte) error {
	if t.usd, t.told = numberIn(data); t.told {
		return nil
	}
	var parts struct {
		Total jsontext.Value `json:"total_cost"`
	}
	if json.Unmarshal(data, &parts) == nil && len(parts.Total) > 0 {
		t.usd, t.told = numberIn(parts.Total)
	}
	return nil
}

type listed[T any] struct {
	value T
}

func (l *listed[T]) UnmarshalJSON(data []byte) error {
	var value T
	if json.Unmarshal(data, &value) == nil {
		l.value = value
	}
	return nil
}

func usdPerToken(listed listedUSD) (int64, bool) {
	usd, err := strconv.ParseFloat(string(listed), 64)
	if err != nil || !domain.BelievableTokenPrice(usd, 1) {
		return 0, false
	}
	return int64(math.Round(usd * microUSDPerUSD * tokensPerPrice)), true
}

func listedPrice(input, output, cached, written listedUSD) (price, bool) {
	var p price
	var ok bool
	if p.input, ok = usdPerToken(input); !ok {
		return price{}, false
	}
	if p.output, ok = usdPerToken(output); !ok {
		return price{}, false
	}
	p.cached, p.written = p.input, p.input
	if cached != "" {
		if p.cached, ok = usdPerToken(cached); !ok {
			return price{}, false
		}
	}
	if written != "" {
		if p.written, ok = usdPerToken(written); !ok {
			return price{}, false
		}
	}
	return p, true
}

func effortsAmong(levels, offered []string) []string {
	var kept []string
	for _, level := range levels {
		if slices.Contains(offered, level) {
			kept = append(kept, level)
		}
	}
	return kept
}
