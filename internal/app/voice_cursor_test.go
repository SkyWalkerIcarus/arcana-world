package app

import (
	"testing"
	"time"

	"arcana-world/internal/danmaku"
	"arcana-world/internal/presentation"
	"arcana-world/internal/tts/provider"
)

func TestSpeechRulesAndAntiSpam(t *testing.T) {
	settings, err := provider.DefaultSettings().Normalize()
	if err != nil {
		t.Fatalf("DefaultSettings().Normalize() error = %v", err)
	}
	rules := NewSpeechRules(settings)
	if rules.QueueLimit() != 3 {
		t.Fatalf("QueueLimit() = %d, want 3", rules.QueueLimit())
	}

	templates := presentation.DefaultTemplates(false)
	var cursor VoiceCursor
	t0 := time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local)

	// 1. 普通用户不带问号/触发词：默认开启触发词过滤，应跳过。
	if _, _, _, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "1001", User: "路人", Text: "晚上好"}, templates, rules, t0, nil); ok {
		t.Fatal("ordinary chat without trigger keyword should be skipped")
	}

	// 2. 普通用户带全角/半角问号：应命中并带上用户名，同时生成冷却键。
	text, voice, cdKey, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "1001", User: "路人", Text: "今天播多久？"}, templates, rules, t0, nil)
	if !ok || text != "路人说：今天播多久？" || voice != "" || cdKey != "1001" {
		t.Fatalf("got (%q, %q, %q, %v), want (路人说：今天播多久？, \"\", 1001, true)", text, voice, cdKey, ok)
	}
	cursor.recordCooldown(cdKey, t0, rules.cooldown)

	// 3. 冷却期间（10s < 20s）同用户再发问号：应跳过。
	if _, _, _, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "1001", User: "路人", Text: "真的吗?"}, templates, rules, t0.Add(10*time.Second), nil); ok {
		t.Fatal("message within per-user cooldown should be skipped")
	}
	// 超过 20s 后允许再次朗读。
	if _, _, _, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "1001", User: "路人", Text: "现在呢?"}, templates, rules, t0.Add(21*time.Second), nil); !ok {
		t.Fatal("message after cooldown expiry should pass")
	}

	// 4. 超长弹幕默认跳过（超过 35 字）。
	longMsg := "这是一段非常非常非常非常非常非常非常非常非常非常非常非常非常非常非常长的提问？"
	if _, _, _, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "1002", User: "长文", Text: longMsg}, templates, rules, t0, nil); ok {
		t.Fatal("overlong message should be skipped in skip mode")
	}

	// 5. 切换为截断模式后应保留前 35 字。
	truncSettings, err := settings.WithValue("max_chars_action", "truncate").Normalize()
	if err != nil {
		t.Fatalf("truncate settings normalize error = %v", err)
	}
	truncRules := NewSpeechRules(truncSettings)
	text, _, _, ok = cursor.prepare(danmaku.Event{Kind: "chat", UID: "1002", User: "长文", Text: longMsg}, templates, truncRules, t0, nil)
	wantTrunc := "长文说：" + presentation.TruncateText(longMsg, 35)
	if !ok || text != wantTrunc {
		t.Fatalf("truncate got (%q, %v), want (%q, true)", text, ok, wantTrunc)
	}

	// 6. 白名单用户（35488867）无视触发词、无视超长、无视 CD，且跳过用户名并使用云希音色。
	wlLong := "这是一段没有问号而且超过三十五个字的白名单超长普通弹幕测试内容继续加长到足够长度"
	text, voice, cdKey, ok = cursor.prepare(danmaku.Event{Kind: "chat", UID: "35488867", User: "Skywalker", Text: wlLong}, templates, rules, t0, nil)
	if !ok || text != wlLong || voice != "zh-CN-YunxiNeural" || cdKey != "" {
		t.Fatalf("whitelist got (%q, %q, %q, %v), want full text + Yunxi + no cooldown", text, voice, cdKey, ok)
	}

	// 7. 黑名单优先于白名单。
	blSettings, err := settings.WithValue("blacklist_uids", "35488867, 1003").Normalize()
	if err != nil {
		t.Fatalf("blacklist settings normalize error = %v", err)
	}
	blRules := NewSpeechRules(blSettings)
	if _, _, _, ok := cursor.prepare(danmaku.Event{Kind: "chat", UID: "35488867", User: "Skywalker", Text: "黑名单优先?"}, templates, blRules, t0, nil); ok {
		t.Fatal("blacklist must override whitelist")
	}

	// 8. 礼物等非普通弹幕不受触发词/黑名单过滤影响。
	if text, _, _, ok := cursor.prepare(danmaku.Event{Kind: "gift", UID: "1003", User: "观众", Gift: "小心心", Count: 1}, templates, blRules, t0, nil); !ok || text == "" {
		t.Fatalf("gift event should not be blocked by chat filters: (%q, %v)", text, ok)
	}

	// 9. Optional 字段显式清空后不应回填默认值。
	cleared, err := settings.WithValue("whitelist_uids", "").WithValue("trigger_only", "off").Normalize()
	if err != nil {
		t.Fatalf("cleared normalize error = %v", err)
	}
	if cleared.Values()["whitelist_uids"] != "" {
		t.Fatalf("whitelist_uids = %q, want empty", cleared.Values()["whitelist_uids"])
	}
	if NewSpeechRules(cleared).TriggerOnly() {
		t.Fatal("trigger_only should be off")
	}
}
