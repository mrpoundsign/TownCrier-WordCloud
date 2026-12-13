package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mrpoundsign/TownCrier/pkg/pluginv1"
)

func TestStripEmoteSpans(t *testing.T) {
	msg := "hello Kappa world PogChamp!"
	// "Kappa" is runes [6:11], "PogChamp" is runes [18:26]
	spans := []*pluginv1.EmoteSpan{
		{Start: 6, End: 11, Name: "Kappa"},
		{Start: 18, End: 26, Name: "PogChamp"},
	}
	got := stripEmoteSpans(msg, spans)
	require.Equal(t, "hello  world !", got)
}

func TestShouldSkipMessage(t *testing.T) {
	opts := filterOptions{
		IgnoreBots:        true,
		IgnoreBroadcaster: true,
		IgnoreBotCommands: true,
		IgnoredUsers:      "blockeduser",
	}
	tcCfg := tcFilterLists{
		IgnoredPrefixes:     []string{"!"},
		BotCommandTriggers:  []string{"%hug", "#song"},
		CustomBots:          map[string]bool{"mycustombot": true},
		BroadcasterAccounts: map[string]bool{"mrpoundsign": true},
	}

	require.True(t, shouldSkipMessage("viewer1", "mrpoundsign", "hello", "", true, opts, tcCfg))
	require.True(t, shouldSkipMessage("mycustombot", "mrpoundsign", "hello", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("mrpoundsign", "mrpoundsign", "hello", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("blockeduser", "mrpoundsign", "hello", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("viewer1", "mrpoundsign", "!lurk", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("viewer1", "mrpoundsign", "%hug @bob", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("viewer1", "mrpoundsign", "#song", "", false, opts, tcCfg))
	require.True(t, shouldSkipMessage("viewer1", "mrpoundsign", "custom", "dropped_bot_command", false, opts, tcCfg))
	require.False(t, shouldSkipMessage("viewer1", "mrpoundsign", "awesome stream!", "", false, opts, tcCfg))
}

func TestExtractFilteredWords(t *testing.T) {
	opts := filterOptions{
		IgnoreEmotes:   true,
		IgnoreMentions: true,
		IgnoredWords:   "test,testing",
	}
	raw := "Hey @friend Kappa check https://example.com test stream awesome!"
	spans := []*pluginv1.EmoteSpan{
		{Start: 12, End: 17, Name: "Kappa"},
	}
	words := extractFilteredWords(raw, spans, opts)
	require.Equal(t, []string{"check", "stream", "awesome"}, words)
}

func TestComputeLayoutAndRenderSVGAndPNG(t *testing.T) {
	now := time.Now()
	counts := map[string]int{
		"stream": 15,
		"music":  10,
		"print":  7,
		"hello":  4,
	}
	lastSeen := map[string]time.Time{
		"stream": now,
		"music":  now.Add(-90 * time.Second),
		"print":  now.Add(-150 * time.Second),
		"hello":  now.Add(-200 * time.Second),
	}

	placed := computeWordCloudLayout(counts, lastSeen, now, 180, true, 50, cloudWidth, cloudHeight)
	require.Len(t, placed, 4)
	require.Equal(t, "stream", placed[0].Word)
	require.InDelta(t, 1.0, placed[0].Opacity, 0.01)
	require.InDelta(t, 0.35, placed[3].Opacity, 0.01)

	svgBytes := renderWordCloudSVG(placed, "Test Header", cloudWidth, cloudHeight)
	require.True(t, strings.Contains(string(svgBytes), "<svg"))
	require.True(t, strings.Contains(string(svgBytes), "stream"))

	pngBytes := renderWordCloudPNG(placed, "Test Header", int(cloudWidth), int(cloudHeight))
	require.NotEmpty(t, pngBytes)
	cfg, err := png.DecodeConfig(bytes.NewReader(pngBytes))
	require.NoError(t, err)
	require.Equal(t, int(cloudWidth), cfg.Width)
	require.Equal(t, int(cloudHeight), cfg.Height)
}

func TestManifestOverlayWidgetPercentageBounds(t *testing.T) {
	p := &wordCloudPlugin{}
	man := p.Manifest()
	require.Len(t, man.GetOverlayWidgets(), 1)
	w := man.GetOverlayWidgets()[0]
	require.GreaterOrEqual(t, w.GetDefaultW(), 10.0)
	require.GreaterOrEqual(t, w.GetDefaultH(), 10.0)
	require.GreaterOrEqual(t, w.GetMinW(), 10.0)
	require.GreaterOrEqual(t, w.GetMinH(), 10.0)
}

func TestOverlayAssetsFadeDefaultAndTokenForwarding(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	p.mu.Lock()
	p.words["ancient"] = &wordEntry{Count: 5, LastSeen: time.Now().Add(-1 * time.Hour)}
	p.totalMessages = 1
	p.mu.Unlock()

	ct, body, found, err := p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	require.Contains(t, ct, "application/json")

	var payload overlayPayload
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Len(t, payload.Words, 1)
	require.InDelta(t, 1.0, payload.Words[0].Opacity, 0.01)

	p.mu.Lock()
	p.opts.FadeOverlay = true
	p.mu.Unlock()

	_, bodyFaded, found, err := p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(bodyFaded, &payload))
	require.Len(t, payload.Words, 1)
	require.InDelta(t, 0.35, payload.Words[0].Opacity, 0.01)

	ctHTML, htmlBody, found, err := p.GetOverlayAsset("index.html")
	require.NoError(t, err)
	require.True(t, found)
	require.Contains(t, ctHTML, "text/html")
	htmlStr := string(htmlBody)
	require.Contains(t, htmlStr, "/plugins/com.github.mrpoundsign.wordcloud/overlay/data.json")
	require.Contains(t, htmlStr, "token")
}

func TestSeedEntriesAndDedupOnEvent(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	tOld := time.Unix(1700000000, 0)
	tNew := time.Unix(1700000500, 0)
	entries := []*pluginv1.EventLogEntry{
		{
			Id:              "msg-1",
			Kind:            "message",
			Channel:         "mrpoundsign",
			UserName:        "viewer1",
			RawText:         "awesome stream Kappa",
			EmoteSpans:      []*pluginv1.EmoteSpan{{Start: 15, End: 20, Name: "Kappa"}},
			CreatedAtUnixMs: tOld.UnixMilli(),
		},
		{
			Id:              "msg-2",
			Kind:            "message",
			Channel:         "mrpoundsign",
			UserName:        "nightbot",
			RawText:         "bot message ignored",
			CreatedAtUnixMs: tNew.UnixMilli(),
		},
		{
			Id:              "msg-3",
			Kind:            "message",
			Channel:         "mrpoundsign",
			UserName:        "viewer2",
			RawText:         "!lurk",
			Outcome:         "dropped_bot_command",
			CreatedAtUnixMs: tNew.UnixMilli(),
		},
		{
			Id:              "msg-4",
			Kind:            "message",
			Channel:         "mrpoundsign",
			UserName:        "viewer3",
			RawText:         "awesome vibe",
			CreatedAtUnixMs: tNew.UnixMilli(),
		},
		{
			Id:              "sub-1",
			Kind:            "sub",
			Channel:         "mrpoundsign",
			UserName:        "viewer4",
			RawText:         "subscribed",
			CreatedAtUnixMs: tNew.UnixMilli(),
		},
	}

	p.mu.Lock()
	p.seedEntriesLocked(entries, p.opts, tcFilterLists{}, time.Now())
	p.mu.Unlock()

	require.Equal(t, 2, p.totalMessages)
	require.Equal(t, 2, p.words["awesome"].Count)
	require.Equal(t, tNew.UnixMilli(), p.words["awesome"].LastSeen.UnixMilli())
	require.Equal(t, 1, p.words["stream"].Count)
	require.Equal(t, 1, p.words["vibe"].Count)
	require.Nil(t, p.words["kappa"])
	require.Nil(t, p.words["ignored"])
	require.Nil(t, p.words["subscribed"])

	// Duplicate live event with the same ID as seeded entry must not double-count.
	require.NoError(t, p.OnEvent(&pluginv1.StreamEvent{
		Id:       "msg-1",
		Kind:     "message",
		Channel:  "mrpoundsign",
		UserName: "viewer1",
		Text:     "awesome stream",
	}))
	require.Equal(t, 2, p.totalMessages)
	require.Equal(t, 2, p.words["awesome"].Count)

	// New live event with a fresh ID increments counts normally.
	require.NoError(t, p.OnEvent(&pluginv1.StreamEvent{
		Id:       "msg-5",
		Kind:     "message",
		Channel:  "mrpoundsign",
		UserName: "viewer1",
		Text:     "awesome launch",
	}))
	require.Equal(t, 3, p.totalMessages)
	require.Equal(t, 3, p.words["awesome"].Count)
	require.Equal(t, 1, p.words["launch"].Count)
}

func TestVoiceTranscriptAndSTTLogSearch(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))
	require.True(t, p.opts.IgnoreBroadcaster)
	require.True(t, p.opts.IncludeSTT)

	// Seed an STT entry alongside a chat entry; both should be included and deduped.
	entries := []*pluginv1.EventLogEntry{
		{
			Id:        "msg-10",
			Kind:      "message",
			Channel:   "mrpoundsign",
			UserName:  "viewer1",
			RawText:   "chat hello",
			CreatedAtUnixMs: time.Now().UnixMilli(),
		},
		{
			Id:        "stt-10",
			Kind:      "stt",
			Platform:  "stt",
			RawText:   "spoken microphone stream",
			CreatedAtUnixMs: time.Now().UnixMilli(),
		},
	}
	p.mu.Lock()
	p.seedEntriesLocked(entries, p.opts, tcFilterLists{}, time.Now())
	p.mu.Unlock()
	require.Equal(t, 2, p.totalMessages)
	require.Equal(t, 1, p.words["chat"].Count)
	require.Nil(t, p.words["hello"])
	require.Equal(t, 1, p.words["spoken"].Count)
	require.Equal(t, 1, p.words["microphone"].Count)

	// Duplicate stt_transcript matching seeded ID must not double-count.
	require.NoError(t, p.OnVoiceTranscript(&pluginv1.VoiceTranscriptEvent{
		Id:   "stt-10",
		Text: "spoken microphone stream",
	}))
	require.Equal(t, 2, p.totalMessages)
	require.Equal(t, 1, p.words["spoken"].Count)

	// Standalone wake-word arming event must be ignored.
	require.NoError(t, p.OnVoiceTranscript(&pluginv1.VoiceTranscriptEvent{
		Id:        "stt-11",
		Text:      "octo",
		WakeState: "armed",
	}))
	require.Nil(t, p.words["octo"])

	// Unmuted live STT transcript is added even when IgnoreBroadcaster is true.
	require.NoError(t, p.OnVoiceTranscript(&pluginv1.VoiceTranscriptEvent{
		Id:   "stt-12",
		Text: "printing awesome prototype",
	}))
	require.Equal(t, 3, p.totalMessages)
	require.Equal(t, 1, p.words["printing"].Count)
	require.Equal(t, 1, p.words["prototype"].Count)

	// When IncludeSTT is disabled, live OnVoiceTranscript is ignored.
	p.mu.Lock()
	p.opts.IncludeSTT = false
	p.mu.Unlock()
	require.NoError(t, p.OnVoiceTranscript(&pluginv1.VoiceTranscriptEvent{
		Id:   "stt-13",
		Text: "ignored while disabled",
	}))
	require.Nil(t, p.words["disabled"])

	// Log Search accumulation: IncludeSTT=false excludes STT unless forceIncludeSTT=true.
	counts := make(map[string]int)
	matched := accumulateEntryWords(entries, counts, p.opts, tcFilterLists{}, false)
	require.Equal(t, 1, matched)
	require.Equal(t, 1, counts["chat"])
	require.Zero(t, counts["spoken"])

	countsForced := make(map[string]int)
	matchedForced := accumulateEntryWords(entries, countsForced, p.opts, tcFilterLists{}, true)
	require.Equal(t, 2, matchedForced)
	require.Equal(t, 1, countsForced["spoken"])
}
