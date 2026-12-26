package main

import (
	"strings"
	"sync"

	"github.com/jdkato/prose/v3/tag"
	"github.com/jdkato/prose/v3/tokenize"

	"github.com/mrpoundsign/TownCrier/pkg/pluginv1"
)

type posClass uint8

const (
	posOther posClass = iota
	posNoun
	posAdj
	posAdv
)

type taggedWord struct {
	word string
	pos  posClass
}

var (
	posInitOnce  sync.Once
	posTokenizer *tokenize.Tokenizer
	posTagger    *tag.Tagger
)

func getPOSTools() (*tokenize.Tokenizer, *tag.Tagger) {
	posInitOnce.Do(func() {
		posTokenizer = tokenize.New()
		if tg, err := tag.New(); err == nil {
			posTagger = tg
		}
	})
	return posTokenizer, posTagger
}

func classifyPOSTag(pennTag string) posClass {
	switch pennTag {
	case "NN", "NNS", "NNP", "NNPS":
		return posNoun
	case "JJ", "JJR", "JJS":
		return posAdj
	case "RB", "RBR", "RBS":
		return posAdv
	default:
		return posOther
	}
}

func posAllowed(pos posClass, opts filterOptions) bool {
	if normalizeStrictness(opts.FilterStrictness) == strictnessOff {
		return true
	}
	switch pos {
	case posNoun:
		return true
	case posAdj:
		return opts.IncludeAdjectives
	case posAdv:
		return opts.IncludeAdverbs
	default:
		return false
	}
}

func extractTaggedWords(raw string, spans []*pluginv1.EmoteSpan, opts filterOptions) []taggedWord {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return nil
	}
	if opts.IgnoreEmotes && len(spans) > 0 {
		cleaned = stripEmoteSpans(cleaned, spans)
	}
	cleaned = urlRe.ReplaceAllString(cleaned, " ")
	if opts.IgnoreMentions {
		cleaned = mentionRe.ReplaceAllString(cleaned, " ")
	}
	cleaned = normalizeApostrophes(cleaned)
	customStop := parseCSVSet(opts.IgnoredWords)

	if normalizeStrictness(opts.FilterStrictness) == strictnessOff {
		matches := wordRe.FindAllString(cleaned, -1)
		if len(matches) == 0 {
			return nil
		}
		out := make([]taggedWord, 0, len(matches))
		for _, w := range matches {
			wl := normalizeToken(w)
			if wl == "" || isFilteredWord(wl, opts, customStop) {
				continue
			}
			out = append(out, taggedWord{word: wl, pos: posOther})
		}
		return out
	}

	cleaned = rejoinBrokenHyphenSuffixes(cleaned)

	tok, tagger := getPOSTools()
	if tok == nil || tagger == nil {
		matches := wordRe.FindAllString(cleaned, -1)
		if len(matches) == 0 {
			return nil
		}
		out := make([]taggedWord, 0, len(matches))
		for _, w := range matches {
			wl := normalizeToken(w)
			if wl == "" || isFilteredWord(wl, opts, customStop) {
				continue
			}
			out = append(out, taggedWord{word: wl, pos: posNoun})
		}
		return out
	}

	tokens := tok.Tokenize(cleaned)
	if len(tokens) == 0 {
		return nil
	}
	tagger.TagTokens(tokens)

	out := make([]taggedWord, 0, len(tokens))
	for _, t := range tokens {
		pos := classifyPOSTag(t.Tag)
		if pos == posOther || isCliticFragment(t.Text) {
			continue
		}
		pieces := wordRe.FindAllString(t.Text, -1)
		for i, w := range pieces {
			wl := normalizeToken(w)
			if wl == "" {
				continue
			}
			if t.Tag == "NNS" && i == len(pieces)-1 {
				wl = singularizeNoun(wl)
			}
			if isFilteredWord(wl, opts, customStop) {
				continue
			}
			out = append(out, taggedWord{word: wl, pos: pos})
		}
	}
	return out
}

func extractFilteredWords(raw string, spans []*pluginv1.EmoteSpan, opts filterOptions) []string {
	tagged := extractTaggedWords(raw, spans, opts)
	if len(tagged) == 0 {
		return nil
	}
	out := make([]string, 0, len(tagged))
	for _, tw := range tagged {
		if posAllowed(tw.pos, opts) {
			out = append(out, tw.word)
		}
	}
	return out
}
