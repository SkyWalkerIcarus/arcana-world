// Package provider 定义语音供应商的参数、校验和持久化设置，不创建语音进程或网络连接。
package provider

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"arcana-world/internal/domain"
	"arcana-world/internal/i18n"
)

// Option 是固定选项字段的一个可选值。
type Option struct {
	ID    string
	Label i18n.Key
}

// Field 描述一个供应商参数；Options 非空时只能从中选择，Secret 字段保存在凭据后端。
// Optional 为 true 时，显式保存的空字符串不会回填为默认值。
type Field struct {
	ID       string
	Label    i18n.Key
	Default  string
	Secret   bool
	Optional bool
	Options  []Option
}

// Provider 将界面描述与轻量校验集中在同一个注册项。
type Provider struct {
	ID            string
	Name          i18n.Key
	SettingsTitle i18n.Key
	Fields        []Field
	Model         bool // 需要先安装本地语音模型。
	Validate      func(map[string]string) error
}

var chineseVoices = []Option{
	{"zh-CN-XiaoxiaoNeural", i18n.OutputVoiceXiaoxiao},
	{"zh-CN-XiaoyiNeural", i18n.OutputVoiceXiaoyi},
	{"zh-CN-YunxiNeural", i18n.OutputVoiceYunxi},
	{"zh-CN-YunjianNeural", i18n.OutputVoiceYunjian},
	{"zh-CN-YunxiaNeural", i18n.OutputVoiceYunxia},
	{"zh-CN-YunyangNeural", i18n.OutputVoiceYunyang},
	{"zh-HK-HiuGaaiNeural", i18n.OutputVoiceHiuGaai},
	{"zh-HK-WanLungNeural", i18n.OutputVoiceWanLung},
	{"zh-TW-HsiaoChenNeural", i18n.OutputVoiceHsiaoChen},
	{"zh-TW-YunJheNeural", i18n.OutputVoiceYunJhe},
}

var providers = []Provider{
	{
		ID: "edge", Name: i18n.TTSEdge, SettingsTitle: i18n.TTSEdgeSettings,
		Fields: []Field{
			{ID: "voice", Label: i18n.OutputVoice, Default: "zh-CN-XiaoxiaoNeural", Options: chineseVoices},
			{ID: "skip_name_uids", Label: i18n.TTSEdgeSkipNameUIDs, Default: "35488867, 3632315039222220", Optional: true},
			{ID: "override_voice", Label: i18n.TTSEdgeOverrideVoice, Default: "zh-CN-YunxiNeural", Options: chineseVoices},
			{ID: "override_voice_uids", Label: i18n.TTSEdgeOverrideVoiceUIDs, Default: "35488867, 3632315039222220", Optional: true},
			{ID: "max_chars", Label: i18n.TTSEdgeMaxChars, Default: "35"},
			{ID: "max_chars_action", Label: i18n.TTSEdgeMaxCharsAction, Default: "skip", Options: []Option{
				{"skip", i18n.TTSEdgeMaxCharsSkip},
				{"truncate", i18n.TTSEdgeMaxCharsTruncate},
			}},
			{ID: "user_cooldown_sec", Label: i18n.TTSEdgeUserCooldown, Default: "20"},
			{ID: "queue_limit", Label: i18n.TTSEdgeQueueLimit, Default: "3"},
			{ID: "trigger_only", Label: i18n.TTSEdgeTriggerOnly, Default: "on", Options: []Option{
				{"on", i18n.TTSEdgeTriggerOn},
				{"off", i18n.TTSEdgeTriggerOff},
			}},
			{ID: "trigger_keywords", Label: i18n.TTSEdgeTriggerKeywords, Default: "?, ？", Optional: true},
			{ID: "whitelist_uids", Label: i18n.TTSEdgeWhitelistUIDs, Default: "35488867, 3632315039222220", Optional: true},
			{ID: "blacklist_uids", Label: i18n.TTSEdgeBlacklistUIDs, Default: "", Optional: true},
		},
		Validate: func(values map[string]string) error {
			if err := validateEdgeVoice(values["voice"]); err != nil {
				return err
			}
			if err := validateEdgeVoice(values["override_voice"]); err != nil {
				return err
			}
			if err := validateEdgeUIDList(values["skip_name_uids"], i18n.TTSEdgeSkipNameUIDs); err != nil {
				return err
			}
			if err := validateEdgeUIDList(values["override_voice_uids"], i18n.TTSEdgeOverrideVoiceUIDs); err != nil {
				return err
			}
			if err := validateEdgeIntRange(values["max_chars"], 0, 500, i18n.TTSEdgeMaxChars); err != nil {
				return err
			}
			if values["max_chars_action"] != "skip" && values["max_chars_action"] != "truncate" {
				return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(i18n.TTSEdgeMaxCharsAction))
			}
			if err := validateEdgeIntRange(values["user_cooldown_sec"], 0, 3600, i18n.TTSEdgeUserCooldown); err != nil {
				return err
			}
			if err := validateEdgeIntRange(values["queue_limit"], 1, 20, i18n.TTSEdgeQueueLimit); err != nil {
				return err
			}
			if values["trigger_only"] != "on" && values["trigger_only"] != "off" {
				return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(i18n.TTSEdgeTriggerOnly))
			}
			if len(values["trigger_keywords"]) > 4096 {
				return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(i18n.TTSEdgeTriggerKeywords))
			}
			if err := validateEdgeUIDList(values["whitelist_uids"], i18n.TTSEdgeWhitelistUIDs); err != nil {
				return err
			}
			return validateEdgeUIDList(values["blacklist_uids"], i18n.TTSEdgeBlacklistUIDs)
		},
	},
	localProvider("melo", i18n.TTSMelo, i18n.TTSMeloSettings, nil, ""),
	localProvider("kokoro", i18n.TTSKokoro, i18n.TTSKokoroSettings, kokoroVoices(), "3"),
	localProvider("piper", i18n.TTSPiper, i18n.TTSPiperSettings, []Option{{"0", i18n.TTSPiperVoice}}, "0"),
	{
		ID: "qwen", Name: i18n.TTSQwen, SettingsTitle: i18n.TTSQwenSettings,
		Fields: []Field{
			{ID: "base_url", Label: i18n.TTSBaseURL, Default: "https://dashscope.aliyuncs.com/api/v1"},
			{ID: "api_key", Label: i18n.TTSAPIKey, Secret: true},
			{ID: "model", Label: i18n.TTSCloudModel, Default: "qwen3-tts-flash"},
			{ID: "voice", Label: i18n.OutputVoice, Default: "Cherry"},
			{ID: "language", Label: i18n.TTSLanguage, Default: "Auto"},
		},
		Validate: validateQwen,
	},
	{
		ID: "doubao", Name: i18n.TTSDoubao, SettingsTitle: i18n.TTSDoubaoSettings,
		Fields: []Field{
			{ID: "base_url", Label: i18n.TTSBaseURL, Default: "https://openspeech.bytedance.com"},
			{ID: "api_key", Label: i18n.TTSAPIKey, Secret: true},
			{ID: "resource_id", Label: i18n.TTSResourceID, Default: "seed-tts-2.0"},
			{ID: "voice", Label: i18n.OutputVoice, Default: "zh_female_vv_uranus_bigtts"},
		},
		Validate: validateDoubao,
	},
}

func localProvider(id string, name, title i18n.Key, voices []Option, defaultVoice string) Provider {
	backend := "webgpu"
	if id == "piper" {
		backend = "cpu"
	}
	fields := []Field{
		{ID: "backend", Label: i18n.TTSMeloBackend, Default: backend, Options: []Option{{"webgpu", i18n.TTSMeloBackendWebGPU}, {"cpu", i18n.TTSMeloBackendCPU}}},
		{ID: "threads", Label: i18n.TTSThreads, Default: "4"},
		{ID: "speed", Label: i18n.TTSSpeed, Default: "1"},
	}
	if len(voices) != 0 {
		fields = append(fields, Field{ID: "voice", Label: i18n.OutputVoice, Default: defaultVoice, Options: voices})
	}
	return Provider{
		ID: id, Name: name, SettingsTitle: title, Model: true, Fields: fields,
		Validate: func(values map[string]string) error {
			if values["backend"] != "webgpu" && values["backend"] != "cpu" {
				return errors.New(i18n.T(i18n.OutputMeloBackendInvalid))
			}
			threads, err := strconv.Atoi(values["threads"])
			if err != nil || threads < 1 || threads > 32 {
				return errors.New(i18n.T(i18n.OutputMeloThreadsInvalid))
			}
			speed, err := strconv.ParseFloat(values["speed"], 64)
			if err != nil || math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0.5 || speed > 2 {
				return errors.New(i18n.T(i18n.OutputMeloSpeedInvalid))
			}
			if len(voices) != 0 {
				for _, voice := range voices {
					if values["voice"] == voice.ID {
						return nil
					}
				}
				return errors.New(i18n.T(i18n.OutputVoiceUnsupported))
			}
			return nil
		},
	}
}

// 音色顺序对应上游 v1.1 voices.bin，不能按音色名称中的编号推算。
// https://k2-fsa.github.io/sherpa/onnx/tts/all/Chinese-English/kokoro-multi-lang-v1_1.html
func kokoroVoices() []Option {
	voices := make([]Option, 103)
	for id := range voices {
		voices[id] = Option{strconv.Itoa(id), i18n.Key("tts.voice.kokoro." + strconv.Itoa(id))}
	}
	return voices
}

// All 返回独立的描述，调用方不能修改注册表。
func All() []Provider {
	result := make([]Provider, len(providers))
	for i, provider := range providers {
		result[i] = cloneProvider(provider)
	}
	return result
}

func cloneProvider(provider Provider) Provider {
	provider.Fields = append([]Field(nil), provider.Fields...)
	for i := range provider.Fields {
		provider.Fields[i].Options = append([]Option(nil), provider.Fields[i].Options...)
	}
	return provider
}

func validateEdgeVoice(voice string) error {
	for _, option := range chineseVoices {
		if voice == option.ID {
			return nil
		}
	}
	return errors.New(i18n.T(i18n.OutputVoiceUnsupported))
}

func validateEdgeUIDList(raw string, label i18n.Key) error {
	if len(raw) > 4096 {
		return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(label))
	}
	for _, part := range splitUIDList(raw) {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(label))
			}
		}
	}
	return nil
}

func splitUIDList(raw string) []string {
	return strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', ';', '；', '、', '\n', '\r', '\t', ' ', '\u3000':
			return true
		}
		return false
	})
}

// ParseUIDSet 将逗号、分号或空白分隔的 UID 列表解析为查询集合。
func ParseUIDSet(raw string) map[string]struct{} {
	parts := splitUIDList(raw)
	if len(parts) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		if part != "" {
			set[part] = struct{}{}
		}
	}
	return set
}

func validateEdgeIntRange(raw string, minVal, maxVal int, label i18n.Key) error {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < minVal || n > maxVal {
		return fmt.Errorf(i18n.T(i18n.TTSFieldInvalid), i18n.T(i18n.TTSEdgeName), i18n.T(label))
	}
	return nil
}

// ParseKeywords 按逗号、分号、顿号或换行拆分触发词，统一大小写与全半角并去重。
func ParseKeywords(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', '，', ';', '；', '、', '\n', '\r':
			return true
		}
		return false
	})
	if len(parts) == 0 {
		return nil
	}
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		word := domain.FoldBlockText(strings.TrimSpace(part))
		if word == "" {
			continue
		}
		if _, dup := seen[word]; dup {
			continue
		}
		seen[word] = struct{}{}
		out = append(out, word)
	}
	return out
}

// ByID 返回指定供应商的描述副本。
func ByID(id string) (Provider, bool) {
	provider, ok := byID(id)
	if !ok {
		return Provider{}, false
	}
	return cloneProvider(provider), true
}

func byID(id string) (Provider, bool) {
	for _, provider := range providers {
		if provider.ID == id {
			return provider, true
		}
	}
	return Provider{}, false
}
