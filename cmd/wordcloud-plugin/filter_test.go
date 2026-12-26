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
		IncludeAdjectives: true,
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
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		MinWordLength:     3,
	}
	raw := "I don’t think it’s working, doesn’t matter, wasn’t ready, didn’t work, haven’t tried, isn’t fine, you’re cool — shader!"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"shader"}, words)
}

func TestStretchedFillersAndLaughs(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		MinWordLength:     3,
	}
	raw := "soooo yessss noooo hahahaha loooool uhhhh bruhhhh book, balloon, shader"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"book", "balloon", "shader"}, words)

	min2 := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		MinWordLength:     2,
	}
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

func TestClosedClassFunctionWordsRemoved(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		IncludeAdverbs:    true,
		MinWordLength:     2,
	}
	raw := "if else and or but when how you you're youre they them theirs should ought more most too very down above below though unless whereas shouldn't shouldve vulture cloud"
	words := extractFilteredWords(raw, nil, opts)
	require.Equal(t, []string{"vulture", "cloud"}, words)
}

func TestPOSFilteringAndToggles(t *testing.T) {
	raw := "Let's stream music slowly and add a quick catch to stop the bright cloud"

	nounsOnly := extractFilteredWords(raw, nil, filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: false,
		IncludeAdverbs:    false,
		MinWordLength:     3,
	})
	require.Contains(t, nounsOnly, "music")
	require.Contains(t, nounsOnly, "catch")
	require.Contains(t, nounsOnly, "cloud")
	require.NotContains(t, nounsOnly, "stream")
	require.NotContains(t, nounsOnly, "add")
	require.NotContains(t, nounsOnly, "stop")
	require.NotContains(t, nounsOnly, "bright")
	require.NotContains(t, nounsOnly, "slowly")

	nounsAndAdj := extractFilteredWords(raw, nil, filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		IncludeAdverbs:    false,
		MinWordLength:     3,
	})
	require.Contains(t, nounsAndAdj, "bright")
	require.NotContains(t, nounsAndAdj, "slowly")

	withAdv := extractFilteredWords("really very too basically slowly moving the bright cloud", nil, filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		IncludeAdverbs:    true,
		MinWordLength:     3,
	})
	require.Contains(t, withAdv, "slowly")
	require.Contains(t, withAdv, "bright")
	require.Contains(t, withAdv, "cloud")
	for _, filler := range []string{"really", "very", "too", "basically", "moving"} {
		require.NotContains(t, withAdv, filler)
	}
}

func TestRetroactivePOSTogglesAndIgnoreNamesUI(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))

	now := time.Now()
	require.NoError(t, p.OnEvent(&pluginv1.StreamEvent{
		Id:          "ev-1",
		Kind:        "message",
		Channel:     "mrpoundsign",
		UserName:    "karenchaudesigns",
		DisplayName: "KarenChauDesigns",
		Text:        "Karen saw a bright cloud slowly drifting over Hawaii",
	}))

	// Default: nouns + adjectives included, adverbs excluded, Karen excluded.
	_, body, found, err := p.GetOverlayAsset("data.json")
	require.NoError(t, err)
	require.True(t, found)
	var payload overlayPayload
	require.NoError(t, json.Unmarshal(body, &payload))
	words := make([]string, 0, len(payload.Words))
	for _, pw := range payload.Words {
		words = append(words, pw.Word)
	}
	require.Contains(t, words, "cloud")
	require.Contains(t, words, "bright")
	require.Contains(t, words, "hawaii")
	require.NotContains(t, words, "karen")
	require.NotContains(t, words, "slowly")

	// Toggle IncludeAdverbs on & IncludeAdjectives off & IgnoreNames off retroactively.
	p.mu.Lock()
	p.opts.IncludeAdjectives = false
	p.opts.IncludeAdverbs = true
	p.opts.IgnoreNames = false
	updated := p.buildOverlayPayloadLocked(now, false)
	p.mu.Unlock()

	updatedWords := make([]string, 0, len(updated.Words))
	for _, pw := range updated.Words {
		updatedWords = append(updatedWords, pw.Word)
	}
	require.Contains(t, updatedWords, "cloud")
	require.Contains(t, updatedWords, "hawaii")
	require.Contains(t, updatedWords, "slowly")
	require.Contains(t, updatedWords, "karen")
	require.NotContains(t, updatedWords, "bright")
}

func TestUsernameAndFirstNameFiltering(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		IgnoreNames:       true,
		MinWordLength:     3,
	}
	seen := make(map[string]struct{})
	recordSeenUser(seen, "karenchaudesigns", "KarenChauDesigns")
	recordSeenUser(seen, "pawliemorph", "Pawliemorph")
	recordSeenUser(seen, "retromakertv", "RetroMakerTV")
	recordSeenUser(seen, "dark_3rd_dimension", "dark_3rd_dimension")

	ignoredNames := buildIgnoredNameSet(seen, opts, tcFilterLists{})
	counts := map[string]int{
		"karen":      5,
		"chau":       3,
		"pawliemorph": 4,
		"retromaker": 4,
		"michael":    4,
		"vulture":    6,
		"balatro":    4,
		"hawaii":     3,
		"youtube":    3,
		"towncrier":  3,
		"river":      3,
		"summer":     3,
		"rose":       3,
		"ruby":       3,
		"penny":      3,
		"hunter":     3,
		"dark":       3,
		"designs":    3,
	}

	scored := scoreWordsWithNames(counts, opts, nil, false, ignoredNames)
	got := make(map[string]bool, len(scored))
	for _, s := range scored {
		got[s.word] = true
	}

	for _, removed := range []string{"karen", "chau", "pawliemorph", "retromaker", "michael"} {
		require.False(t, got[removed], "expected name/handle %q to be filtered", removed)
	}
	for _, kept := range []string{"vulture", "balatro", "hawaii", "youtube", "towncrier", "river", "summer", "rose", "ruby", "penny", "hunter", "dark", "designs"} {
		require.True(t, got[kept], "expected non-person noun/dictionary word %q to be kept", kept)
	}
}

func TestSessionIDFDefaultsFalse(t *testing.T) {
	p := &wordCloudPlugin{}
	require.NoError(t, p.Init(nil))
	require.False(t, p.opts.BoostUniqueSession)
	require.True(t, p.opts.IgnoreNames)
	require.True(t, p.opts.IncludeAdjectives)
	require.False(t, p.opts.IncludeAdverbs)

	man := p.Manifest()
	var foundIDF, foundNames, foundAdj, foundAdv bool
	for _, f := range man.GetGlobalSettingsSchema() {
		switch f.GetKey() {
		case "boost_unique_session":
			foundIDF = true
			require.False(t, f.GetDefaultValue().GetBoolVal())
		case "ignore_names":
			foundNames = true
			require.True(t, f.GetDefaultValue().GetBoolVal())
		case "include_adjectives":
			foundAdj = true
			require.True(t, f.GetDefaultValue().GetBoolVal())
		case "include_adverbs":
			foundAdv = true
			require.False(t, f.GetDefaultValue().GetBoolVal())
		}
	}
	require.True(t, foundIDF && foundNames && foundAdj && foundAdv)
}

func TestPluralSingularizationAndMerging(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		IgnoreNames:       true,
		MinWordLength:     3,
	}

	raw := "New emotes, summaries, vultures, glitches, movies, emojis, viruses, bosses, and shout-outs " +
		"plus boss, moss, news, series, graphics, status, focus, tetris, chaos, and the dice"
	words := extractFilteredWords(raw, nil, opts)
	got := make(map[string]int, len(words))
	for _, w := range words {
		got[w]++
	}

	for _, expected := range []string{"emote", "summary", "vulture", "glitch", "movie", "emoji", "virus", "shout-out"} {
		require.Positive(t, got[expected], "expected singularized word %q", expected)
	}
	require.Equal(t, 2, got["boss"], "bosses and boss should merge into boss")
	for _, unexpected := range []string{"emotes", "summaries", "vultures", "glitches", "movies", "emojis", "viruses", "bosses", "shout-outs"} {
		require.Zero(t, got[unexpected], "expected plural %q to be merged", unexpected)
	}
	for _, invariant := range []string{"moss", "news", "series", "graphics", "status", "focus", "tetris", "chaos", "dice"} {
		require.Positive(t, got[invariant], "expected invariant word %q to stay intact", invariant)
		require.Equal(t, invariant, singularizeNoun(invariant))
	}

	// Co-occurrence merging & custom/name suppression in scoreWordsWithNames.
	counts := map[string]int{
		"emote":     12,
		"emotes":    7,
		"summary":   13,
		"summaries": 7,
		"karens":    3,
		"vulture":   5,
	}
	scored := scoreWordsWithNames(counts, opts, nil, false, nil)
	byWord := make(map[string]int, len(scored))
	for _, s := range scored {
		byWord[s.word] = s.count
	}
	require.Equal(t, 19, byWord["emote"])
	require.Equal(t, 20, byWord["summary"])
	require.Equal(t, 5, byWord["vulture"])
	require.Zero(t, byWord["emotes"])
	require.Zero(t, byWord["summaries"])
	require.Zero(t, byWord["karens"])

	// Ignoring singular "emote" suppresses both "emote" and "emotes".
	ignoreOpts := opts
	ignoreOpts.IgnoredWords = "emote"
	ignoredScored := scoreWordsWithNames(counts, ignoreOpts, nil, false, nil)
	for _, s := range ignoredScored {
		require.NotEqual(t, "emote", s.word)
		require.NotEqual(t, "emotes", s.word)
	}

	// Strictness Off leaves plurals unmerged and untouched.
	offWords := extractFilteredWords("emotes summaries", nil, filterOptions{
		FilterStrictness: strictnessOff,
		MinWordLength:    3,
	})
	require.Equal(t, []string{"emotes", "summaries"}, offWords)
}

func TestHyphenatedWordsAndBrokenSuffixes(t *testing.T) {
	opts := filterOptions{
		FilterStrictness:  strictnessStandard,
		IncludeAdjectives: true,
		MinWordLength:     3,
	}

	raw := "Uh-oh turn-ing the camera, work-ing on a shader, slow-ly drifting. Mm-hmm low-hanging cloud plug-in text-to-speech shout-outs"
	words := extractFilteredWords(raw, nil, opts)
	got := make(map[string]int, len(words))
	for _, w := range words {
		got[w]++
	}

	for _, removed := range []string{"ing", "turn", "work", "turning", "working", "uh-oh", "mm-hmm", "in", "out"} {
		require.Zero(t, got[removed], "expected %q to be removed", removed)
	}
	for _, kept := range []string{"camera", "shader", "low-hanging", "cloud", "plug-in", "text-to-speech", "shout-out"} {
		require.Positive(t, got[kept], "expected %q to remain", kept)
	}
}
