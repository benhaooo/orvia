package models

import (
	"encoding/json"
	"strings"

	"orvia/internal/agent"
)

// Protocol 是模型服务的接口协议，存在 model_services.api。
type Protocol string

const (
	ProtocolOpenAI    Protocol = "openai"
	ProtocolAnthropic Protocol = "anthropic"
	ProtocolGoogle    Protocol = "google"
)

func (p Protocol) valid() bool {
	return p == ProtocolOpenAI || p == ProtocolAnthropic || p == ProtocolGoogle
}

// 预设标识，存在 model_services.provider。agent 包按它做各家接口的特殊处理（例如 deepseek）。
const (
	ProviderDeepSeek  = "deepseek"
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
	ProviderGoogle    = "google"
	ProviderQwen      = "qwen"
	ProviderDoubao    = "doubao"
	ProviderCustom    = "custom"
)

// Preset 只用来在后台预填表单；运行时只读数据库中的值。
type Preset struct {
	Provider string        `json:"provider"`
	Name     string        `json:"name"`
	API      Protocol      `json:"api"`
	BaseURL  string        `json:"baseUrl"`
	Models   []PresetModel `json:"models"`
}

type PresetModel struct {
	Name          string       `json:"name"`
	Model         string       `json:"model"`
	Vision        bool         `json:"vision"`
	ContextWindow int          `json:"contextWindow,omitempty"`
	Price         *agent.Price `json:"price,omitempty"`
}

// 只写核实过的模型参数（窗口以服务商报错为准）。没有核实的服务商只给地址，模型由管理员填写。
var Presets = []Preset{
	// DeepSeek 只在 Anthropic 兼容接口上认标准的联网搜索写法；OpenAI 兼容接口会忽略它。价格取非高峰时段。
	{Provider: ProviderDeepSeek, Name: "DeepSeek", API: ProtocolAnthropic, BaseURL: "https://api.deepseek.com/anthropic", Models: []PresetModel{
		{Name: "DeepSeek Flash", Model: "deepseek-flash", ContextWindow: 1_048_576, Price: &agent.Price{Input: 0.15, Output: 0.6, CacheRead: 0.003}},
		{Name: "DeepSeek V4 Pro", Model: "deepseek-v4-pro", ContextWindow: 1_048_576, Price: &agent.Price{Input: 0.66, Output: 1.98, CacheRead: 0.022}},
	}},
	{Provider: ProviderOpenAI, Name: "OpenAI", API: ProtocolOpenAI, BaseURL: "https://api.openai.com/v1"},
	{Provider: ProviderAnthropic, Name: "Anthropic", API: ProtocolAnthropic, BaseURL: "https://api.anthropic.com"},
	{Provider: ProviderGoogle, Name: "Gemini", API: ProtocolGoogle, BaseURL: "https://generativelanguage.googleapis.com/v1beta"},
	{Provider: ProviderQwen, Name: "通义千问", API: ProtocolOpenAI, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	{Provider: ProviderDoubao, Name: "豆包（火山方舟）", API: ProtocolOpenAI, BaseURL: "https://ark.cn-beijing.volces.com/api/v3"},
	{Provider: ProviderCustom, Name: "自定义（OpenAI 兼容）", API: ProtocolOpenAI},
}

func presetOf(provider string) *Preset {
	for i := range Presets {
		if Presets[i].Provider == provider {
			return &Presets[i]
		}
	}
	return nil
}

func (p *Preset) model(name string) *PresetModel {
	for i := range p.Models {
		if p.Models[i].Model == name {
			return &p.Models[i]
		}
	}
	return nil
}

func intOf(v *int32) int {
	if v == nil {
		return 0
	}
	return int(*v)
}

func int32Of(v int) *int32 {
	if v <= 0 {
		return nil
	}
	n := int32(v)
	return &n
}

func priceJSON(p *agent.Price) []byte {
	raw, _ := json.Marshal(p)
	return raw
}

func trim(s string) string { return strings.TrimSpace(s) }
