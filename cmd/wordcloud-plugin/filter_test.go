package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mrpoundsign/TownCrier/pkg/pluginv1"
)

func TestRealStreamFillerRegression(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		WeightCommonWords: true,
		MinWordLength:     3,
		MinWordCount:      1,
	}

	sample := "Alright hey guys, going to try some stuff, I mean what's working? " +
		"They're basically on the 8th version, sure let's check the summary for the llm worker, " +
		"youtube music, filament, and laser! laser laser filament summary llm worker"

	words := extractFilteredWords(sample, nil, opts)
	counts := make(map[string]int)
	for _, w := range words {
		counts[w]++
	}

	filteredOut := []string{
		"going", "kind", "try", "stuff", "hey", "sure", "working",
		"let's", "mean", "what's", "they're", "basically", "8th", "alright", "guys",
	}
	for _, f := range filteredOut {
		require.Zero(t, counts[f], "expected filler word %q to be filtered", f)
	}

	retained := []string{"summary", "llm", "worker", "music", "youtube", "filament", "laser"}
	for _, r := range retained {
		require.Positive(t, counts[r], "expected topical word %q to be retained", r)
	}

	scored := scoreWords(counts, opts, nil, false)
	require.NotEmpty(t, scored)
	topWords := make([]string, 0, len(scored))
	for _, s := range scored {
		topWords = append(topWords, s.word)
	}
	// Topical words with count 2+ should rank above generic Tier-1 "version" (0.35x).
	require.Contains(t, topWords[:4], "laser")
	require.Contains(t, topWords[:4], "filament")
	require.Contains(t, topWords[:4], "summary")
}

func TestCurlyApostrophesAndContractions(t *testing.T) {
	opts := filterOptions{FilterStrictness: strictnessStandard, MinWordLength: 3}
	raw := "I don’t think it’s working, doesn’t matter, wasn’t ready, didn’t work, haven’t tried, isn’t fine, you’re cool — shader!"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"matter", "shader"}, words)
}

func TestStretchedFillersAndLaughs(t *testing.T) {
	opts := filterOptions{FilterStrictness: strictnessStandard, MinWordLength: 3}
	raw := "soooo yessss noooo hahahaha loooool uhhhh bruhhhh book ahead balloon shader"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"book", "ahead", "balloon", "shader"}, words)

	min2 := filterOptions{FilterStrictness: strictnessStandard, MinWordLength: 2}
	require.Equal(t, []string{"3d", "printer"}, extractFilteredWords("3d printer", nil, min2))
}

func TestPossessiveNormalization(t *testing.T) {
	opts := filterOptions{FilterStrictness: strictnessStandard, MinWordLength: 3}
	raw := "printer's nozzle and someone's laser"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"printer", "nozzle", "laser"}, words)
}

func TestFilterStrictnessLevels(t *testing.T) {
	raw := "the stream chat check awesome laser filament"

	offWords := extractFilteredWords(raw, nil, filterOptions{FilterStrictness: strictnessOff, MinWordLength: 3})
	require.Contains(t, offWords, "the")
	require.Contains(t, offWords, "stream")
	require.Contains(t, offWords, "laser")

	stdWords := extractFilteredWords(raw, nil, filterOptions{FilterStrictness: strictnessStandard, MinWordLength: 3})
	require.NotContains(t, stdWords, "the")
	require.Contains(t, stdWords, "stream")
	require.Contains(t, stdWords, "chat")
	require.Contains(t, stdWords, "laser")

	strictWords := extractFilteredWords(raw, nil, filterOptions{FilterStrictness: strictnessStrict, MinWordLength: 3})
	require.Equal(t, []string{"laser", "filament"}, strictWords)
}

func TestCommonalityWeighting(t *testing.T) {
	counts := map[string]int{
		"stream": 10,
		"people": 10,
		"laser":  5,
	}

	weighted := scoreWords(counts, filterOptions{
		FilterStrictness:  strictnessStandard,
		WeightCommonWords: true,
		MinWordLength:     3,
	}, nil, false)
	require.Len(t, weighted, 3)
	require.Equal(t, "laser", weighted[0].word)
	require.InDelta(t, 5.0, weighted[0].score, 0.001)
	require.InDelta(t, 3.5, weighted[1].score, 0.001)

	unweighted := scoreWords(counts, filterOptions{
		FilterStrictness:  strictnessStandard,
		WeightCommonWords: false,
		MinWordLength:     3,
	}, nil, false)
	require.Len(t, unweighted, 3)
	require.NotEqual(t, "laser", unweighted[0].word)
}

func TestSessionIDFMultiplierAndScoring(t *testing.T) {
	require.InDelta(t, 1.0, sessionIDFMultiplier("laser", nil), 0.001)
	require.InDelta(t, 1.0, sessionIDFMultiplier("laser", &sessionIDFProfile{TotalSessions: 1, DocFreq: map[string]int{"laser": 1}}), 0.001)

	prof := &sessionIDFProfile{
		TotalSessions: 10,
		DocFreq: map[string]int{
			"crowddj": 10,
		},
	}
	require.InDelta(t, 0.25, sessionIDFMultiplier("crowddj", prof), 0.001)
	require.InDelta(t, 1.0, sessionIDFMultiplier("balatro", prof), 0.001)

	counts := map[string]int{
		"crowddj": 10,
		"balatro": 4,
	}
	scored := scoreWords(counts, filterOptions{
		FilterStrictness:   strictnessStandard,
		BoostUniqueSession: true,
		MinWordLength:      3,
	}, prof, true)
	require.Len(t, scored, 2)
	require.Equal(t, "balatro", scored[0].word)
	require.InDelta(t, 4.0, scored[0].score, 0.001)
	require.InDelta(t, 2.5, scored[1].score, 0.001)
}

func TestRetroactiveIgnoredWordsAndQuickIgnoreUI(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	now := time.Now()
	p.mu.Lock()
	p.words["laser"] = &wordEntry{Count: 8, LastSeen: now}
	p.words["filament"] = &wordEntry{Count: 5, LastSeen: now}
	p.totalMessages = 4
	p.refreshLivePreviewLocked(now)
	p.mu.Unlock()

	require.Equal(t, "laser", p.selectedIgnoreWord)

	// Clicking Quick Ignore bans the selected top word immediately without clearing p.words.
	batch, err := p.OnUIEvent(&pluginv1.UIEvent{NodeId: "quick_ignore_btn"})
	require.NoError(t, err)
	require.NotNil(t, batch)

	p.mu.Lock()
	require.Contains(t, p.opts.IgnoredWords, "laser")
	require.NotNil(t, p.words["laser"])
	payload := p.buildOverlayPayloadLocked(now, false)
	svgBytes, _ := p.buildLiveWordCloudArtifactsLocked(now)
	p.mu.Unlock()

	words := make([]string, 0, len(payload.Words))
	for _, pw := range payload.Words {
		words = append(words, pw.Word)
	}
	require.NotContains(t, words, "laser")
	require.Contains(t, words, "filament")
	require.NotContains(t, string(svgBytes), ">laser<")
	require.Contains(t, string(svgBytes), ">filament<")

	// Verify overlay data.json also omits the retroactively ignored word.
	_, body, found, err := p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	var decoded overlayPayload
	require.NoError(t, json.Unmarshal(body, &decoded))
	require.Len(t, decoded.Words, 1)
	require.Equal(t, "filament", decoded.Words[0].Word)
}

func TestMinWordCountSparseFallback(t *testing.T) {
	counts := map[string]int{
		"laser":    1,
		"filament": 1,
		"nozzle":   1,
	}
	scored := scoreWords(counts, filterOptions{
		FilterStrictness: strictnessStandard,
		MinWordLength:    3,
		MinWordCount:     3,
	}, nil, false)
	require.Len(t, scored, 3)

	many := map[string]int{
		"alpha": 5, "bravo": 5, "charlie": 5, "delta": 5, "echo": 5,
		"foxtrot": 5, "golf": 5, "hotel": 5, "india": 5, "juliet": 5,
		"kilo": 1, "lima": 1,
	}
	filtered := scoreWords(many, filterOptions{
		FilterStrictness: strictnessStandard,
		MinWordLength:    3,
		MinWordCount:     3,
	}, nil, false)
	require.Len(t, filtered, 10)
}
