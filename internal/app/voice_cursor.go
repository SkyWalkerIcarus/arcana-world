package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"arcana-world/internal/danmaku"
	"arcana-world/internal/domain"
	"arcana-world/internal/presentation"
	"arcana-world/internal/tts"
	"arcana-world/internal/tts/provider"
)

// SpeechRules 保存按 UID 生效的播报覆盖、防刷屏与过滤规则。
type SpeechRules struct {
	skipName        map[string]struct{}
	overrideVoice   string
	overrideUIDs    map[string]struct{}
	maxChars        int
	maxCharsAction  string
	cooldown        time.Duration
	queueLimit      int
	triggerOnly     bool
	triggerKeywords []string
	whitelistUIDs   map[string]struct{}
	blacklistUIDs   map[string]struct{}
}

func NewSpeechRules(settings provider.Settings) SpeechRules {
	if settings.Provider != "edge" {
		return SpeechRules{}
	}
	values := settings.Values()
	maxChars, _ := strconv.Atoi(values["max_chars"])
	if maxChars < 0 {
		maxChars = 0
	}
	action := values["max_chars_action"]
	if action != "truncate" {
		action = "skip"
	}
	cooldownSec, _ := strconv.Atoi(values["user_cooldown_sec"])
	if cooldownSec < 0 {
		cooldownSec = 0
	}
	queueLimit, _ := strconv.Atoi(values["queue_limit"])
	if queueLimit < 1 {
		queueLimit = 3
	}
	return SpeechRules{
		skipName:        provider.ParseUIDSet(values["skip_name_uids"]),
		overrideVoice:   values["override_voice"],
		overrideUIDs:    provider.ParseUIDSet(values["override_voice_uids"]),
		maxChars:        maxChars,
		maxCharsAction:  action,
		cooldown:        time.Duration(cooldownSec) * time.Second,
		queueLimit:      queueLimit,
		triggerOnly:     values["trigger_only"] == "on",
		triggerKeywords: provider.ParseKeywords(values["trigger_keywords"]),
		whitelistUIDs:   provider.ParseUIDSet(values["whitelist_uids"]),
		blacklistUIDs:   provider.ParseUIDSet(values["blacklist_uids"]),
	}
}

func (r SpeechRules) QueueLimit() int { return r.queueLimit }

func (r SpeechRules) SkipName(e danmaku.Event) bool {
	if e.Kind != "chat" || e.UID == "" {
		return false
	}
	_, ok := r.skipName[e.UID]
	return ok
}

func (r SpeechRules) VoiceFor(e danmaku.Event) string {
	if r.overrideVoice == "" || e.UID == "" {
		return ""
	}
	if _, ok := r.overrideUIDs[e.UID]; ok {
		return r.overrideVoice
	}
	return ""
}

func (r SpeechRules) IsBlacklisted(e danmaku.Event) bool {
	if e.Kind != "chat" || e.UID == "" {
		return false
	}
	_, ok := r.blacklistUIDs[e.UID]
	return ok
}

func (r SpeechRules) IsWhitelisted(e danmaku.Event) bool {
	if e.Kind != "chat" || e.UID == "" {
		return false
	}
	_, ok := r.whitelistUIDs[e.UID]
	return ok
}

func (r SpeechRules) MatchesTrigger(text string) bool {
	if len(r.triggerKeywords) == 0 {
		return false
	}
	folded := domain.FoldBlockText(text)
	for _, kw := range r.triggerKeywords {
		if strings.Contains(folded, kw) {
			return true
		}
	}
	return false
}

const voiceBatch = 64

// VoiceCursor 在房间切换或播报器重启时建立基线，禁止重播历史。
type VoiceCursor struct {
	room      int64
	latest    uint64
	lastSpoke map[string]time.Time
}

func (v VoiceCursor) Ready(room int64) bool { return v.room == room && room > 0 }

func (v *VoiceCursor) Read(h *danmaku.History, room int64) ([]danmaku.Event, error) {
	if !v.Ready(room) {
		latest, err := h.LatestSequence(room)
		if err == nil {
			v.room, v.latest = room, latest
		}
		return nil, err
	}
	entries, err := h.PageAfter(room, 0, v.latest, voiceBatch)
	if err == nil && len(entries) != 0 {
		v.latest = entries[0].Sequence
	}
	return entries, err
}

func (v *VoiceCursor) prepare(e danmaku.Event, templates *presentation.TemplateSet, rules SpeechRules, now time.Time, templateError func(error)) (text, voice, cooldownKey string, ok bool) {
	if e.Kind == "chat" {
		// 黑名单优先级最高，直接跳过普通弹幕。
		if rules.IsBlacklisted(e) {
			return "", "", "", false
		}
		whitelisted := rules.IsWhitelisted(e)
		if !whitelisted {
			if rules.TriggerOnly() && !rules.MatchesTrigger(e.Text) {
				return "", "", "", false
			}
			if rules.maxChars > 0 {
				cleanBody := presentation.PlainText(e.Text, tts.MaxTextRunes-1)
				if utf8.RuneCountInString(cleanBody) > rules.maxChars {
					if rules.maxCharsAction == "skip" {
						return "", "", "", false
					}
					e.Text = presentation.TruncateText(cleanBody, rules.maxChars)
				}
			}
			if rules.cooldown > 0 {
				key := e.UID
				if key == "" {
					key = e.User
				}
				if key != "" {
					if last, exists := v.lastSpoke[key]; exists && now.Sub(last) < rules.cooldown {
						return "", "", "", false
					}
					cooldownKey = key
				}
			}
		}
	}
	var rendered string
	if rules.SkipName(e) {
		rendered = e.Text
	} else {
		var err error
		rendered, err = templates.RenderTTS(e)
		if err != nil && templateError != nil {
			templateError(err)
		}
	}
	text = presentation.PlainText(rendered, tts.MaxTextRunes-1)
	if text == "" {
		return "", "", "", false
	}
	return text, rules.VoiceFor(e), cooldownKey, true
}

func (r SpeechRules) TriggerOnly() bool { return r.triggerOnly }

func (v *VoiceCursor) recordCooldown(key string, now time.Time, cooldown time.Duration) {
	if key == "" || cooldown <= 0 {
		return
	}
	if v.lastSpoke == nil {
		v.lastSpoke = make(map[string]time.Time)
	}
	if len(v.lastSpoke) > 256 {
		for k, ts := range v.lastSpoke {
			if now.Sub(ts) >= cooldown {
				delete(v.lastSpoke, k)
			}
		}
	}
	v.lastSpoke[key] = now
}

// Speak 按接收顺序交付本批消息。模板错误不影响回退文本，但与播放错误分开提示。
func (v *VoiceCursor) Speak(manager *tts.Manager, templates *presentation.TemplateSet, entries []danmaku.Event, disabled []string, muted presentation.BlockMatcher, rules SpeechRules, templateError, playbackError func(error)) {
	for _, e := range slices.Backward(entries) {
		if e.RoomID != v.room || e.Deleted || !presentation.Enabled(disabled, e) || muted.Blocks(e) {
			continue
		}
		now := time.Now()
		text, voice, cooldownKey, ok := v.prepare(e, templates, rules, now, templateError)
		if !ok {
			continue
		}
		switch err := manager.EnqueueWithVoice(text, voice); err {
		case tts.ErrClosed, tts.ErrStopping:
			return
		case nil:
			v.recordCooldown(cooldownKey, now, rules.cooldown)
		case tts.ErrQueueFull:
		default:
			playbackError(err)
		}
	}
}
