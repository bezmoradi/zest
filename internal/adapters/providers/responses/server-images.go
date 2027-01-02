package responses

import (
	"github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	serverImageBytes  = 5 << 20 / 4 * 3
	serverPromptBytes = 20 << 20 / 4 * 3
	serverImageEdge   = 2000
	serverImageCount  = 20
)

var serverImages = domain.ImageLimits{MaxBytes: serverImageBytes, MaxEdge: serverImageEdge, MaxCount: serverImageCount, MaxTotalBytes: serverPromptBytes}
