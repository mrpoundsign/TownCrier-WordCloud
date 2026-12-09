package main

import (
	"bytes"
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
	require.Equal(t, []string{"hey", "check", "stream", "awesome"}, words)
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
	require.Less(t, placed[3].Opacity, 0.2)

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
