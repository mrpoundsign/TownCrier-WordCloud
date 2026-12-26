package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mrpoundsign/TownCrier/pkg/pluginsdk"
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
		IgnoreEmotes:      true,
		IgnoreMentions:    true,
		IncludeAdjectives: true,
		IgnoredWords:      "test,testing",
	}
	raw := "Hey @friend Kappa check https://example.com test stream awesome!"
	spans := []*pluginv1.EmoteSpan{
		{Start: 12, End: 17, Name: "Kappa"},
	}
	words := extractFilteredWords(raw, spans, opts)
	require.Equal(t, []string{"stream", "awesome"}, words)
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
	require.GreaterOrEqual(t, man.GetMaxMemoryMb(), uint32(128))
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
	require.Contains(t, htmlStr, "/plugins/com.github.mrpoundsign.wordcloud/overlay/")
	require.Contains(t, htmlStr, "data/")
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
	require.Nil(t, p.words["spoken"])
	require.Equal(t, 1, p.words["microphone"].Count)

	// Duplicate stt_transcript matching seeded ID must not double-count.
	require.NoError(t, p.OnVoiceTranscript(&pluginv1.VoiceTranscriptEvent{
		Id:   "stt-10",
		Text: "spoken microphone stream",
	}))
	require.Equal(t, 2, p.totalMessages)
	require.Equal(t, 1, p.words["microphone"].Count)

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
	require.Nil(t, p.words["printing"])
	require.Equal(t, 1, p.words["awesome"].Count)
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
	require.Equal(t, 1, countsForced["microphone"])
}

func TestRotatedWordCloudLayoutAndRendering(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))
	require.True(t, p.opts.RotateWords)

	var foundRotate bool
	for _, f := range p.Manifest().GetGlobalSettingsSchema() {
		if f.GetKey() == "rotate_words" {
			foundRotate = true
			require.True(t, f.GetDefaultValue().GetBoolVal())
		}
	}
	require.True(t, foundRotate)

	scored := make([]scoredWord, 0, 30)
	for i := range 30 {
		scored = append(scored, scoredWord{
			word:  fmt.Sprintf("topic%02d", i),
			count: 35 - i,
			score: float64(35 - i),
		})
	}

	placed1 := computeScoredWordCloudLayout(scored, nil, time.Time{}, 0, false, 100, true, cloudWidth, cloudHeight)
	placed2 := computeScoredWordCloudLayout(scored, nil, time.Time{}, 0, false, 100, true, cloudWidth, cloudHeight)
	require.Len(t, placed1, 30)
	require.Equal(t, 0, placed1[0].Rotate, "top word must remain horizontal")

	var firstRotated *placedWord
	for i := range placed1 {
		require.Equal(t, placed1[i].Rotate, placed2[i].Rotate, "rotation must be deterministic per word")
		if placed1[i].Rotate == -90 && firstRotated == nil {
			firstRotated = &placed1[i]
		}
	}
	require.NotNil(t, firstRotated, "expected at least one -90 rotated word")

	svgBytes := renderWordCloudSVG(placed1, "Rotated Cloud", cloudWidth, cloudHeight)
	require.Contains(t, string(svgBytes), `transform="rotate(-90 `)

	pngBytes := renderWordCloudPNG(placed1, "Rotated Cloud", int(cloudWidth), int(cloudHeight))
	img, err := png.Decode(bytes.NewReader(pngBytes))
	require.NoError(t, err)

	bg := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	minX := max(0, int(firstRotated.X)-firstRotated.Size)
	maxX := min(int(cloudWidth)-1, int(firstRotated.X)+firstRotated.Size)
	minY := max(0, int(firstRotated.Y)-len(firstRotated.Word)*firstRotated.Size)
	maxY := min(int(cloudHeight)-1, int(firstRotated.Y)+len(firstRotated.Word)*firstRotated.Size)
	hasInk := false
	for y := minY; y <= maxY && !hasInk; y++ {
		for x := minX; x <= maxX; x++ {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if c != bg {
				hasInk = true
				break
			}
		}
	}
	require.True(t, hasInk, "expected non-background pixels inside rotated word %q bounding region", firstRotated.Word)

	flat := computeScoredWordCloudLayout(scored, nil, time.Time{}, 0, false, 100, false, cloudWidth, cloudHeight)
	for _, pw := range flat {
		require.Equal(t, 0, pw.Rotate)
	}
	flatSVG := renderWordCloudSVG(flat, "Flat Cloud", cloudWidth, cloudHeight)
	require.NotContains(t, string(flatSVG), `transform="rotate(`)
}

func TestOverlayDataAssetDimensionRoutes(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	p.mu.Lock()
	p.words["stream"] = &wordEntry{Count: 10, NounCount: 10, LastSeen: time.Now()}
	p.words["overlay"] = &wordEntry{Count: 6, NounCount: 6, LastSeen: time.Now()}
	p.totalMessages = 2
	p.mu.Unlock()

	// Invalid paths must return found=false.
	for _, bad := range []string{"data/abcxdef.json", "data/0x500.json", "data/-100x200.json", "data/100x200x300.json", "data/sub/800x600.json", "data/fixed-bad.json"} {
		_, _, found, err := p.GetOverlayAsset(bad)
		require.NoError(t, err, bad)
		require.False(t, found, "expected 404 for %s", bad)
	}

	// Default data.json uses 960x560 in auto mode.
	_, body, found, err := p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	var payload overlayPayload
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, cloudWidth, payload.Width)
	require.Equal(t, cloudHeight, payload.Height)
	require.Equal(t, overlaySizeModeAuto, payload.SizeMode)

	// Dynamic viewport routes work in auto mode (wide & tall).
	_, body, found, err = p.GetOverlayAsset("data/1600x250.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, 1600.0, payload.Width)
	require.Equal(t, 250.0, payload.Height)

	_, body, found, err = p.GetOverlayAsset("data/400x900.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, 400.0, payload.Width)
	require.Equal(t, 900.0, payload.Height)

	// Out-of-range dimensions clamp to [200..3840] x [150..2160].
	_, body, found, err = p.GetOverlayAsset("data/50x9999.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, float64(minOverlayWidth), payload.Width)
	require.Equal(t, float64(maxOverlayHeight), payload.Height)

	// Custom mode overrides both data.json and viewport-sized data/<w>x<h>.json.
	p.mu.Lock()
	p.opts.OverlaySizeMode = overlaySizeModeCustom
	p.opts.OverlayWidth = 1280
	p.opts.OverlayHeight = 320
	p.mu.Unlock()

	_, body, found, err = p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, 1280.0, payload.Width)
	require.Equal(t, 320.0, payload.Height)
	require.Equal(t, overlaySizeModeCustom, payload.SizeMode)

	_, body, found, err = p.GetOverlayAsset("data/1600x250.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, 1280.0, payload.Width)
	require.Equal(t, 320.0, payload.Height)

	// Explicit fixed-<w>x<h>.json overrides even custom mode.
	_, body, found, err = p.GetOverlayAsset("data/fixed-1200x300.json")
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, json.Unmarshal(body, &payload))
	require.Equal(t, 1200.0, payload.Width)
	require.Equal(t, 300.0, payload.Height)
}

func TestEllipticalLayoutExtremeAspectRatios(t *testing.T) {
	scored := make([]scoredWord, 0, 24)
	for i := range 24 {
		scored = append(scored, scoredWord{
			word:  fmt.Sprintf("topic%02d", i),
			count: 30 - i,
			score: float64(30 - i),
		})
	}
	cases := []struct {
		name   string
		width  float64
		height float64
	}{
		{name: "wide banner", width: 1600, height: 250},
		{name: "tall sidebar", width: 320, height: 900},
		{name: "large 1080p", width: 1920, height: 1080},
		{name: "small box", width: 240, height: 180},
	}

	var wideSpreadX, wideSpreadY, tallSpreadX, tallSpreadY float64
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			placed := layoutScoredWords(scored, nil, time.Time{}, 0, false, 100, true, tc.width, tc.height, 16.0)
			require.NotEmpty(t, placed)
			require.Equal(t, "topic00", placed[0].Word, "top word must never be dropped")

			minX, maxX := placed[0].X, placed[0].X
			minY, maxY := placed[0].Y, placed[0].Y
			for _, pw := range placed {
				require.GreaterOrEqual(t, pw.X, 0.0)
				require.LessOrEqual(t, pw.X, tc.width)
				require.GreaterOrEqual(t, pw.Y, 0.0)
				require.LessOrEqual(t, pw.Y, tc.height)
				minX = min(minX, pw.X)
				maxX = max(maxX, pw.X)
				minY = min(minY, pw.Y)
				maxY = max(maxY, pw.Y)
			}
			if tc.name == "wide banner" {
				wideSpreadX = maxX - minX
				wideSpreadY = maxY - minY
			}
			if tc.name == "tall sidebar" {
				tallSpreadX = maxX - minX
				tallSpreadY = maxY - minY
			}
		})
	}
	require.Greater(t, wideSpreadX, wideSpreadY*2.0, "wide banner layout should spread horizontally")
	require.Greater(t, tallSpreadY, tallSpreadX*1.5, "tall sidebar layout should spread vertically")
}

func TestOverlayStyleSchemaAndOnOverlayStyleChanged(t *testing.T) {
	var _ pluginsdk.OverlayStylePlugin = (*wordCloudPlugin)(nil)

	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	schema := p.Manifest().GetOverlayWidgets()[0].GetStyleSchema()
	keys := make(map[string]*pluginv1.SettingField, len(schema))
	for _, f := range schema {
		keys[f.GetKey()] = f
	}
	for _, want := range []string{"overlay_size_mode", "overlay_width", "overlay_height", "fade_overlay", "fade_seconds", "rotate_words", "max_words"} {
		require.Contains(t, keys, want)
	}
	require.Equal(t, overlaySizeModeAuto, keys["overlay_size_mode"].GetDefaultValue().GetStringVal())
	require.Equal(t, cloudWidth, keys["overlay_width"].GetDefaultValue().GetNumberVal())
	require.Equal(t, cloudHeight, keys["overlay_height"].GetDefaultValue().GetNumberVal())

	// Seed custom filter & dimension options.
	p.mu.Lock()
	p.opts.IgnoredWords = "customkeep"
	p.opts.OverlaySizeMode = overlaySizeModeCustom
	p.opts.OverlayWidth = 1024
	p.opts.OverlayHeight = 400
	p.mu.Unlock()

	// Empty style update must not clobber existing settings.
	require.NoError(t, p.OnOverlayStyleChanged(&pluginv1.OnOverlayStyleChangedRequest{}))
	require.NoError(t, p.OnOverlayStyleChanged(&pluginv1.OnOverlayStyleChangedRequest{Values: &pluginv1.SettingsMap{}}))
	require.Equal(t, overlaySizeModeCustom, p.opts.OverlaySizeMode)
	require.Equal(t, 1024, p.opts.OverlayWidth)
	require.Equal(t, 400, p.opts.OverlayHeight)
	require.Equal(t, "customkeep", p.opts.IgnoredWords)

	// Partial style update changes only specified fields and clamps bounds.
	vals := pluginsdk.EnsureSettingsMap(nil)
	pluginsdk.SetSettingNumber(vals, "overlay_width", 5000)
	pluginsdk.SetSettingNumber(vals, "overlay_height", 50)
	pluginsdk.SetSettingBool(vals, "fade_overlay", true)
	require.NoError(t, p.OnOverlayStyleChanged(&pluginv1.OnOverlayStyleChangedRequest{WidgetId: "wordcloud", Values: vals}))

	require.Equal(t, overlaySizeModeCustom, p.opts.OverlaySizeMode)
	require.Equal(t, maxOverlayWidth, p.opts.OverlayWidth)
	require.Equal(t, minOverlayHeight, p.opts.OverlayHeight)
	require.True(t, p.opts.FadeOverlay)
	require.Equal(t, "customkeep", p.opts.IgnoredWords)
	require.True(t, p.opts.RotateWords)
}

func TestOverlayHTMLResponsiveSizing(t *testing.T) {
	p := &wordCloudPlugin{}
	_, htmlBody, found, err := p.GetOverlayAsset("index.html")
	require.NoError(t, err)
	require.True(t, found)
	html := string(htmlBody)
	require.Contains(t, html, "window.innerWidth")
	require.Contains(t, html, "window.innerHeight")
	require.Contains(t, html, `addEventListener("resize"`)
	require.Contains(t, html, "ResizeObserver")
	require.Contains(t, html, "data/fixed-")
	require.Contains(t, html, "canvasW")
	require.Contains(t, html, "canvasH")
	require.Contains(t, html, "stroke-width: 0.08em;")
}
