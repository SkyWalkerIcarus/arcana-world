package app

import (
	"slices"

	"arcana-world/internal/danmaku"
	"arcana-world/internal/presentation"
	"arcana-world/internal/tts"
	"arcana-world/internal/tts/provider"
)

// SpeechRules 保存按 UID 生效的播报覆盖规则（跳过用户名 / 指定 Edge 音色）。
type SpeechRules struct {
	skipName      map[string]struct{}
	overrideVoice string
	overrideUIDs  map[string]struct{}
}

func NewSpeechRules(settings provider.Settings) SpeechRules {
	if settings.Provider != "edge" {
		return SpeechRules{}
	}
	values := settings.Values()
	return SpeechRules{
		skipName:      provider.ParseUIDSet(values["skip_name_uids"]),
		overrideVoice: values["override_voice"],
		overrideUIDs:  provider.ParseUIDSet(values["override_voice_uids"]),
	}
}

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

const voiceBatch = 64

// VoiceCursor 在房间切换或播报器重启时建立基线，禁止重播历史。
type VoiceCursor struct {
	room   int64
	latest uint64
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

// Speak 按接收顺序交付本批消息。模板错误不影响回退文本，但与播放错误分开提示。
func (v VoiceCursor) Speak(manager *tts.Manager, templates *presentation.TemplateSet, entries []danmaku.Event, disabled []string, muted presentation.BlockMatcher, rules SpeechRules, templateError, playbackError func(error)) {
	for _, e := range slices.Backward(entries) {
		if e.RoomID != v.room || e.Deleted || !presentation.Enabled(disabled, e) || muted.Blocks(e) {
			continue
		}
		var rendered string
		if rules.SkipName(e) {
			rendered = e.Text
		} else {
			var err error
			rendered, err = templates.RenderTTS(e)
			if err != nil {
				templateError(err)
			}
		}
		text := presentation.PlainText(rendered, tts.MaxTextRunes-1)
		if text == "" {
			continue
		}
		switch err := manager.EnqueueWithVoice(text, rules.VoiceFor(e)); err {
		case tts.ErrClosed, tts.ErrStopping:
			return
		case nil, tts.ErrQueueFull:
		default:
			playbackError(err)
		}
	}
}
