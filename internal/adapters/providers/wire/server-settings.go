package wire

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	conversation "github.com/bezmoradi/zest/internal/core/conversation/domain"
)

const (
	serverModelKey  = "model"
	serverFormatKey = "api"
	serverModelsKey = "models"
	serverWindowKey = "context_window"
)

type ServerSettings struct {
	Model  string
	Format string
	Models map[string]ServerModel
}

type ServerModel struct {
	Format string
	Window int
}

func (r SettingsReader) server(table map[string]any) (ServerSettings, error) {
	var s ServerSettings
	var err error
	if s.Model, err = r.text(table, serverModelKey, conversation.ModelProblem); err != nil {
		return ServerSettings{}, err
	}
	if s.Format, err = r.text(table, serverFormatKey, formatProblem); err != nil {
		return ServerSettings{}, err
	}
	if table["key_source"] == "env" && table["api_key_env"] == nil {
		return ServerSettings{}, fmt.Errorf("provider.%s.key_source is \"env\", but provider.%s.api_key_env names no variable", r.Provider, r.Provider)
	}
	raw, ok := table[serverModelsKey]
	if !ok {
		return s, nil
	}
	models, isTable := raw.(map[string]any)
	if !isTable {
		return ServerSettings{}, fmt.Errorf("provider.%s.%s must be a table for each model, such as [provider.%s.%s.\"my-model\"], got %s", r.Provider, serverModelsKey, r.Provider, serverModelsKey, Written(raw))
	}
	s.Models = make(map[string]ServerModel, len(models))
	for _, id := range slices.Sorted(maps.Keys(models)) {
		if s.Models[id], err = r.serverModel(id, models[id]); err != nil {
			return ServerSettings{}, err
		}
	}
	return s, nil
}

func (r SettingsReader) serverModel(id string, raw any) (ServerModel, error) {
	own := SettingsReader{Provider: r.Provider + "." + serverModelsKey + "." + strconv.Quote(id)}
	if problem := conversation.ModelProblem(id); problem != "" {
		return ServerModel{}, fmt.Errorf("the model name in [provider.%s] %s", own.Provider, problem)
	}
	table, isTable := raw.(map[string]any)
	if !isTable {
		return ServerModel{}, fmt.Errorf("provider.%s must be a table, got %s", own.Provider, Written(raw))
	}
	for _, k := range slices.Sorted(maps.Keys(table)) {
		if k != serverFormatKey && k != serverWindowKey {
			return ServerModel{}, fmt.Errorf("unknown key %q in [provider.%s]; it takes %s and %s", k, own.Provider, serverFormatKey, serverWindowKey)
		}
	}
	format, err := own.text(table, serverFormatKey, formatProblem)
	if err != nil {
		return ServerModel{}, err
	}
	window, _, err := own.whole(table, serverWindowKey, 1, conversation.MostContextTokens, "tokens", "")
	return ServerModel{Format: format, Window: window}, err
}

func formatProblem(format string) string {
	formats := conversation.ServerFormats()
	if slices.Contains(formats, format) {
		return ""
	}
	return "must be " + strings.Join(formats, " or ") + ", the API formats Zest speaks to a server"
}
