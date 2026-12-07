package siliconflow

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultPlazaURL 硅基流动公开模型广场。页面内嵌当前在售模型、价格和能力标记。
	DefaultPlazaURL = "https://cloud.siliconflow.cn/open/models"

	FreeKindFree    = "free"
	FreeKindLimited = "limited"
)

// Model 可供标准 RAG 与 Agent 问答选用的模型。
type Model struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ContextLen  int    `json:"context_len,omitempty"`
	// FreeKind free 为免费，limited 为限时免费 / 限免。
	FreeKind string `json:"free_kind"`
	sort     int
}

type plazaModel struct {
	ModelName           string          `json:"modelName"`
	DisplayName         string          `json:"DisplayName"`
	Desc                string          `json:"desc"`
	ContextLen          int             `json:"contextLen"`
	Price               json.RawMessage `json:"price"`
	InputPrice          json.RawMessage `json:"inputPrice"`
	OutputPrice         json.RawMessage `json:"outputPrice"`
	Pricing             []plazaPrice    `json:"pricing"`
	Status              string          `json:"status"`
	Type                string          `json:"type"`
	SubType             string          `json:"subType"`
	FunctionCallSupport bool            `json:"functionCallSupport"`
	OperationLabel      []string        `json:"operationLabel"`
	Sort                int             `json:"sort"`
}

type plazaPrice struct {
	Price json.RawMessage `json:"price"`
}

// ParseQAModels 从模型广场 HTML（或内嵌的 models JSON）中选出：
// 文本对话、价格为 0（含限时免费）、支持函数调用，且未下架的模型。
// 函数调用用于 Agent 工具检索，对话用于标准 RAG 生成。
func ParseQAModels(page string) ([]Model, error) {
	raws, err := extractModelArrays(page)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]Model, len(raws))
	for _, raw := range raws {
		var list []plazaModel
		if err := json.Unmarshal(raw, &list); err != nil {
			continue
		}
		for _, item := range list {
			model, ok := selectQAModel(item)
			if !ok {
				continue
			}
			prev, exists := seen[model.ID]
			if exists && prev.sort <= model.sort {
				continue
			}
			seen[model.ID] = model
		}
	}
	if len(seen) == 0 {
		return nil, errNoQAModels
	}
	out := make([]Model, 0, len(seen))
	for _, model := range seen {
		out = append(out, model)
	}
	sortModels(out)
	for i := range out {
		out[i].sort = 0
	}
	return out, nil
}

func sortModels(models []Model) {
	// 广场 sort 越小越靠前；相同则按展示名。
	for i := 1; i < len(models); i++ {
		item := models[i]
		j := i
		for j > 0 && modelLess(item, models[j-1]) {
			models[j] = models[j-1]
			j--
		}
		models[j] = item
	}
}

func modelLess(a, b Model) bool {
	if a.sort != b.sort {
		return a.sort < b.sort
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.ID < b.ID
}

func selectQAModel(item plazaModel) (Model, bool) {
	if !modelAvailable(item.Status) {
		return Model{}, false
	}
	if strings.TrimSpace(item.SubType) != "chat" {
		return Model{}, false
	}
	if typ := strings.TrimSpace(item.Type); typ != "" && typ != "text" {
		return Model{}, false
	}
	if !item.FunctionCallSupport || !pricesAreFree(item) {
		return Model{}, false
	}
	id := strings.TrimSpace(item.ModelName)
	if id == "" {
		return Model{}, false
	}
	name := strings.TrimSpace(item.DisplayName)
	if name == "" {
		name = id
	}
	kind := FreeKindFree
	if limitedFree(item.OperationLabel) {
		kind = FreeKindLimited
	}
	return Model{
		ID:          id,
		Name:        name,
		Description: trimRunes(strings.TrimSpace(item.Desc), 180),
		ContextLen:  item.ContextLen,
		FreeKind:    kind,
		sort:        item.Sort,
	}, true
}

func modelAvailable(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "normal", "enable", "enabled", "active":
		return true
	default:
		return false
	}
}

func limitedFree(labels []string) bool {
	for _, label := range labels {
		if strings.Contains(label, "限时免费") || strings.Contains(label, "限免") {
			return true
		}
	}
	return false
}

func pricesAreFree(item plazaModel) bool {
	if len(item.Pricing) > 0 {
		for _, tier := range item.Pricing {
			present, zero := rawPriceIsZero(tier.Price)
			if !present || !zero {
				return false
			}
		}
	} else if present, zero := rawPriceIsZero(item.Price); !present || !zero {
		return false
	}
	if present, zero := rawPriceIsZero(item.InputPrice); present && !zero {
		return false
	}
	if present, zero := rawPriceIsZero(item.OutputPrice); present && !zero {
		return false
	}
	return true
}

func rawPriceIsZero(raw json.RawMessage) (present, zero bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" || text == "null" {
		return false, false
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		value, err := strconv.ParseFloat(strings.TrimSpace(asString), 64)
		return true, err == nil && value == 0
	}
	var asNumber float64
	if err := json.Unmarshal(raw, &asNumber); err == nil {
		return true, asNumber == 0
	}
	return true, false
}

func trimRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max]) + "…"
}

func extractModelArrays(page string) ([]json.RawMessage, error) {
	var arrays []json.RawMessage
	rest := page
	const marker = `self.__next_f.push([1,"`
	for {
		i := strings.Index(rest, marker)
		if i < 0 {
			break
		}
		rest = rest[i+len(marker):]
		raw, next, ok := readJSString(rest)
		if !ok {
			break
		}
		rest = next
		unquoted, err := strconv.Unquote(`"` + raw + `"`)
		if err != nil {
			continue
		}
		if rawArray, ok := findModelsArray(unquoted); ok {
			arrays = append(arrays, rawArray)
		}
	}
	if rawArray, ok := findModelsArray(page); ok {
		arrays = append(arrays, rawArray)
	}
	if len(arrays) == 0 {
		return nil, errPlazaUnparsed
	}
	return arrays, nil
}

func readJSString(s string) (content, rest string, ok bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '\\' {
			if i+1 >= len(s) {
				return "", "", false
			}
			b.WriteByte('\\')
			b.WriteByte(s[i+1])
			i++
			continue
		}
		if c == '"' {
			return b.String(), s[i+1:], true
		}
		b.WriteByte(c)
	}
	return "", "", false
}

func findModelsArray(s string) (json.RawMessage, bool) {
	search := s
	for {
		i := strings.Index(search, `"models"`)
		if i < 0 {
			return nil, false
		}
		rest := strings.TrimLeft(search[i+len(`"models"`):], " \t\r\n")
		search = search[i+len(`"models"`):]
		if !strings.HasPrefix(rest, ":") {
			continue
		}
		rest = strings.TrimLeft(rest[1:], " \t\r\n")
		if !strings.HasPrefix(rest, "[") {
			continue
		}
		raw, ok := sliceJSONValue(rest)
		if ok {
			return json.RawMessage(raw), true
		}
	}
}

func sliceJSONValue(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	var depth int
	inString := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '[', '{':
			depth++
		case ']', '}':
			depth--
			if depth == 0 {
				return s[:i+1], true
			}
		}
	}
	return "", false
}
