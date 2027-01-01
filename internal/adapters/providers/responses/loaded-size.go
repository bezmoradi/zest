package responses

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/zest/internal/adapters/providers/wire"
)

const (
	loadedTimeout = 2 * time.Second
	loadedPause   = time.Minute
	versionPath   = "/v1"
	defaultTag    = ":latest"

	runningPath   = "/api/ps"
	instancesPath = "/api/v1/models"

	raiseRunning = "set OLLAMA_CONTEXT_LENGTH=64000 for the server and start it again"
)

var sizeQuestions = []sizeQuestion{
	{path: runningPath, read: runningSizes, raise: raiseRunning},
	{path: instancesPath, read: instanceSizes},
}

type sizeQuestion struct {
	path  string
	read  func(answer []byte) (sizes map[string]loadedSize, answered bool)
	raise string
}

type loadedSizes struct {
	mu       sync.Mutex
	silent   bool
	answered *sizeQuestion
	pausedTo time.Time
	sizes    map[string]loadedSize
}

type loadedSize struct {
	window  int64
	whole   int64
	onGraph int64
}

func (s loadedSize) slowPart(model string) string {
	if s.whole <= 0 || s.onGraph >= s.whole {
		return ""
	}
	part := max(100*(s.whole-max(s.onGraph, 0))/s.whole, 1)
	return fmt.Sprintf("%d%% of %s runs on the server's slower processor, since it doesn't fit into its graphics memory: a smaller model or less context is faster", part, model)
}

func (l *loadedSizes) of(model string) loadedSize {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sizes[strings.TrimSuffix(model, defaultTag)]
}

func (l *loadedSizes) raise() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.answered == nil {
		return ""
	}
	return l.answered.raise
}

func (l *loadedSizes) learn(sizes map[string]loadedSize) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sizes == nil {
		l.sizes = map[string]loadedSize{}
	}
	for model, size := range sizes {
		if size.window > 0 {
			l.sizes[strings.TrimSuffix(model, defaultTag)] = size
		}
	}
}

func (l *loadedSizes) questions() []sizeQuestion {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case l.silent, time.Now().Before(l.pausedTo):
		return nil
	case l.answered != nil:
		return []sizeQuestion{*l.answered}
	}
	return sizeQuestions
}

func (l *loadedSizes) settle(answered *sizeQuestion) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if answered != nil {
		l.answered = answered
	}
	l.silent = l.answered == nil
}

func (l *loadedSizes) failed() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.silent, l.pausedTo = l.answered == nil, time.Now().Add(loadedPause)
}

func (a *Adapter) readLoaded(ctx context.Context) {
	questions := a.loaded.questions()
	for _, question := range questions {
		answer, err := a.askSize(ctx, question.path)
		if err != nil {
			if ctx.Err() == nil {
				a.loaded.failed()
				a.logger.Warn(ctx, "asking the server for the size of its loaded model failed", "path", question.path, "error", err.Error())
			}
			return
		}
		if sizes, answered := question.read(answer); answered {
			a.loaded.settle(&question)
			a.loaded.learn(sizes)
			return
		}
	}
	if len(questions) > 0 {
		a.loaded.settle(nil)
	}
}

func (a *Adapter) askSize(ctx context.Context, path string) (answer []byte, err error) {
	ctx, cancel := a.answerWithin(ctx, loadedTimeout)
	defer cancel()
	key, err := a.keys.Load(ctx)
	if err != nil {
		return nil, a.keyFailure(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(a.base, versionPath)+path, nil)
	if err != nil {
		return nil, fmt.Errorf("creating the request: %w", err)
	}
	if key.Reveal() != "" {
		req.Header.Set("authorization", "Bearer "+key.Reveal())
	}
	res, err := a.client.Do(req)
	if err != nil {
		return nil, errors.New(wire.NewKeyHider(a.hideKeys, key).Message(wire.ConnectionFailure(err)))
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("closing the answer: %w", cerr))
		}
	}()
	if res.StatusCode != http.StatusOK {
		return nil, nil
	}
	answer, err = io.ReadAll(io.LimitReader(res.Body, wire.MaxModelListBytes))
	if err != nil {
		return nil, fmt.Errorf("reading the answer: %s", wire.NewKeyHider(a.hideKeys, key).Message(err.Error()))
	}
	return answer, nil
}

func runningSizes(answer []byte) (map[string]loadedSize, bool) {
	var running struct {
		Models *[]listed[struct {
			Name    listed[string] `json:"name"`
			Context count          `json:"context_length"`
			Whole   byteCount      `json:"size"`
			OnGraph byteCount      `json:"size_vram"`
		}] `json:"models"`
	}
	if json.Unmarshal(answer, &running) != nil || running.Models == nil {
		return nil, false
	}
	sizes := map[string]loadedSize{}
	for _, m := range *running.Models {
		sizes[m.value.Name.value] = loadedSize{window: int64(m.value.Context), whole: int64(m.value.Whole), onGraph: int64(m.value.OnGraph)}
	}
	return sizes, true
}

type loadedInstance struct {
	ID     listed[string] `json:"id"`
	Config listed[struct {
		Context count `json:"context_length"`
	}] `json:"config"`
}

type instancedModel struct {
	Key       listed[string]                    `json:"key"`
	Instances listed[*[]listed[loadedInstance]] `json:"loaded_instances"`
}

func instanceSizes(answer []byte) (map[string]loadedSize, bool) {
	var list struct {
		Models *[]listed[instancedModel] `json:"models"`
	}
	if json.Unmarshal(answer, &list) != nil || list.Models == nil {
		return nil, false
	}
	models := slices.DeleteFunc(*list.Models, func(m listed[instancedModel]) bool { return m.value.Instances.value == nil })
	if len(models) == 0 && len(*list.Models) > 0 {
		return nil, false
	}
	sizes := map[string]loadedSize{}
	for _, m := range models {
		smallest := int64(0)
		for _, instance := range *m.value.Instances.value {
			window := int64(instance.value.Config.value.Context)
			if window > 0 && (smallest == 0 || window < smallest) {
				smallest = window
			}
		}
		sizes[m.value.Key.value] = loadedSize{window: smallest}
	}
	for _, m := range models {
		for _, instance := range *m.value.Instances.value {
			if instance.value.Config.value.Context > 0 {
				sizes[instance.value.ID.value] = loadedSize{window: int64(instance.value.Config.value.Context)}
			}
		}
	}
	return sizes, true
}
