package responses

import (
	"math"
	"slices"
	"strconv"

	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	tokensPerPrice = 1_000_000
	microUSDPerUSD = 1_000_000

	dearestTokenUSD  = 1
	dearestAnswerUSD = 1_000_000
	dearestMicroUSD  = 1_000_000_000 * microUSDPerUSD
)

var allEfforts = []string{"low", "medium", "high", "xhigh", "max"}

type Model struct {
	ID      string
	window  int64
	longest int64
	efforts []string
	tools   bool
	vision  bool
	search  bool
	noGIF   bool
	tight   string
	pricing pricing
}

type pricing struct {
	known   bool
	assumed bool
	byPlan  bool
	price
	searchMicroUSD int64
}

type price struct {
	input, cached, written, output int64
}

func (m Model) longestAnswer(asked int) int {
	if m.longest > 0 {
		return int(min(int64(asked), m.longest))
	}
	return asked
}

func (p pricing) of(model string, u domain.Usage) domain.Usage {
	u.InputTokens = max(u.InputTokens, 0)
	u.OutputTokens = max(u.OutputTokens, 0)
	u.CacheReadTokens = max(u.CacheReadTokens, 0)
	u.CacheWrite5mTokens = max(u.CacheWrite5mTokens, 0)
	if p.byPlan {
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
	var total float64
	for _, part := range [][2]int64{{u.InputTokens, p.input}, {u.CacheWrite5mTokens, p.written}, {u.CacheReadTokens, p.cached}, {u.OutputTokens, p.output}} {
		total += float64(part[0]) * float64(part[1]) / tokensPerPrice
	}
	u.CostMicroUSD = wholeMicroUSD(total)
	return u
}

func wholeMicroUSD(amount float64) int64 {
	return int64(min(max(math.Ceil(amount), 0), dearestMicroUSD))
}

func amongPrices(usd, dearest float64) bool {
	return usd >= 0 && usd <= dearest
}

func usdPerToken(text string) (int64, bool) {
	usd, err := strconv.ParseFloat(text, 64)
	if err != nil || !amongPrices(usd, dearestTokenUSD) {
		return 0, false
	}
	return int64(math.Round(usd * microUSDPerUSD * tokensPerPrice)), true
}

func listedPrice(input, output, cached, written string) (price, bool) {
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
