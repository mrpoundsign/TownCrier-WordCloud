package main

import (
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/mrpoundsign/TownCrier/pkg/pluginv1"
)

const (
	strictnessOff      = "off"
	strictnessStandard = "standard"
	strictnessStrict   = "strict"
)

var (
	ordinalRe     = regexp.MustCompile(`^[0-9]+(?:st|nd|rd|th)$`)
	laughFillerRe = regexp.MustCompile(`^(?:a?ha+h[ha]*|he+h[he]*|bw?a?ha+[ha]*|lo+l+|lma+o+|lmfa+o+)$`)
	apostropheRep = strings.NewReplacer(
		"\u2019", "'",
		"\u2018", "'",
		"`", "'",
		"\u02bc", "'",
	)
)

const standardStopwordsRaw = `
the be to of and a in that have it for not on with he as you do at this but his by from
they we say her she or an will my one all would there their what so up out if about who
get which go me when make can like time no just him know take into year your good some
could them see other than then now look only come its over think also back after use
two how our work first well way even new want because any these give day most us
is are am was were been being has had did does doing

i'm im you're youre he's hes she's shes it's its we're were they're theyre
i've ive you've youve we've weve they've theyve
i'll you'll youll he'll she'll it'll itll we'll they'll theyll
i'd you'd youd he'd hed she'd it'd we'd they'd theyd
don't dont doesn't doesnt didn't didnt can't cant won't wont wouldn't wouldnt
couldn't couldnt shouldn't shouldnt haven't havent hasn't hasnt hadn't hadnt
isn't isnt aren't arent wasn't wasnt weren't werent ain't aint
let's lets what's whats that's thats there's theres here's heres
who's whos where's wheres when's whens why's whys how's hows
y'all yall o'clock

going went gone getting got gotten making made taking took taken
coming came seeing saw seen looking looks looked saying said telling told
knowing knew thinking thought trying tried try working worked
giving gave given having doing done using used wanting wanted
needing needed need feeling felt meaning meant mean finding found find
keeping kept letting let putting put calling called call asking asked
talking talked talk starting started start turning turned turn
moving moved running ran setting set showing showed shown
hearing heard waiting waited wait holding held
guess guessing guessed suppose hope hoping hoped figure figuring figured
remember happen happened happening might must shall may chatting

um uh hmm mhm huh ah oh oof wow whoa woah yeah yep yup yes nah nope
ok okay alright sure fine anyway anyways basically actually literally
honestly obviously totally definitely probably possibly maybe perhaps
really pretty super quite rather exactly clearly simply seriously certainly
whatever kinda sorta gonna wanna gotta dunno lemme gimme cuz cos tho
hey hello hiya howdy sup wassup bye goodbye cya later
thanks thank thx tysm please pls plz sorry sry welcome cheers
guys folks dude bro bruh man mate
lol lmao lmfao rofl haha hahaha hehe omg wtf wth idk imo imho tbh ngl btw fyi
smh irl afk brb ggs ggwp rip

thing things stuff something anything everything nothing
someone anyone everyone somebody anybody everybody nobody
kind sort lot lots bit couple bunch part ways times days years
today tonight tomorrow yesterday ago again another since while through off
those never always already almost able ready
right left great nice cool fun bad better best worse worst
old big little small large long short high low much many less least
enough whole full real true false
first second third last next
zero one two three four five six seven eight nine ten
eleven twelve twenty thirty forty fifty hundred thousand million half
between among around against across along behind below beneath beside besides
beyond during except inside outside toward towards under until upon within without
either neither both each every other others such own same still
here there where why how whether whose whom
`

const strictExtraStopwordsRaw = `
chat stream streaming streams streamer streamers viewer viewers channel
video videos watch watching watched live audio mic sound listen listening
voice speak speaking spoke read reading write writing wrote type typing
click clicked check checking checked play playing played game games gaming
change changing changed help helping helped open opened opening
close closed closing add added adding bring brought believe understand
forget forgot person people world life place point case fact idea issue
problem question answer reason example number name word words text line
side end head hand mind eye eyes face room home house week month
hour hours minute minutes second seconds morning afternoon evening night
wrong hard easy fast slow early late possible different interesting
awesome amazing funny weird crazy wild insane sweet glad happy sad
fair facts valid based pog poggers hype lurk lurking free
usually normally generally completely entirely absolutely especially
`

var (
	standardStopwords    map[string]bool
	strictExtraStopwords map[string]bool
)

func init() {
	standardStopwords = make(map[string]bool, 420)
	for w := range strings.FieldsSeq(standardStopwordsRaw) {
		standardStopwords[w] = true
	}
	strictExtraStopwords = make(map[string]bool, 160)
	for w := range strings.FieldsSeq(strictExtraStopwordsRaw) {
		strictExtraStopwords[w] = true
	}
}

func normalizeStrictness(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case strictnessOff:
		return strictnessOff
	case strictnessStrict:
		return strictnessStrict
	default:
		return strictnessStandard
	}
}

func strictnessLabel(v string) string {
	switch normalizeStrictness(v) {
	case strictnessOff:
		return "Off"
	case strictnessStrict:
		return "Strict"
	default:
		return "Standard"
	}
}

func normalizeApostrophes(s string) string {
	return apostropheRep.Replace(s)
}

func allSameRune(s string) bool {
	var first rune
	for i, r := range s {
		if i == 0 {
			first = r
			continue
		}
		if r != first {
			return false
		}
	}
	return s != ""
}

func hasTripleRepeat(s string) bool {
	var prev rune
	run := 0
	for i, r := range s {
		if i == 0 || r != prev {
			prev = r
			run = 1
			continue
		}
		run++
		if run >= 3 {
			return true
		}
	}
	return false
}

func collapseRuns(s string, maxRun int) string {
	if maxRun < 1 || s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	var prev rune
	run := 0
	for i, r := range s {
		if i == 0 || r != prev {
			prev = r
			run = 1
			b.WriteRune(r)
			continue
		}
		run++
		if run <= maxRun {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeToken(raw string) string {
	wl := strings.Trim(strings.ToLower(raw), "'_")
	if wl == "" {
		return ""
	}
	if strings.HasSuffix(wl, "'s") && len(wl) > 3 && !standardStopwords[wl] {
		wl = strings.TrimSuffix(wl, "'s")
		wl = strings.Trim(wl, "'_")
	}
	return wl
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isStopword(w string, strictness string, customStop map[string]bool) bool {
	if customStop[w] {
		return true
	}
	switch strictness {
	case strictnessOff:
		return false
	case strictnessStrict:
		return standardStopwords[w] || strictExtraStopwords[w]
	default:
		return standardStopwords[w]
	}
}

func isFilteredWord(wl string, opts filterOptions, customStop map[string]bool) bool {
	minLen := opts.MinWordLength
	if minLen <= 0 {
		minLen = 3
	}
	minLen = max(2, minLen)
	if len(wl) < minLen || isDigits(wl) || ordinalRe.MatchString(wl) || allSameRune(wl) || customStop[wl] {
		return true
	}

	strictness := normalizeStrictness(opts.FilterStrictness)
	if strictness == strictnessOff {
		return false
	}
	if laughFillerRe.MatchString(wl) {
		return true
	}
	if isStopword(wl, strictness, customStop) {
		return true
	}
	if hasTripleRepeat(wl) {
		if c2 := collapseRuns(wl, 2); isStopword(c2, strictness, customStop) || laughFillerRe.MatchString(c2) {
			return true
		}
		if c1 := collapseRuns(wl, 1); isStopword(c1, strictness, customStop) || laughFillerRe.MatchString(c1) {
			return true
		}
	}
	return false
}

func extractFilteredWords(raw string, spans []*pluginv1.EmoteSpan, opts filterOptions) []string {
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

	matches := wordRe.FindAllString(cleaned, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, w := range matches {
		wl := normalizeToken(w)
		if wl == "" || isFilteredWord(wl, opts, customStop) {
			continue
		}
		out = append(out, wl)
	}
	return out
}

type sessionIDFProfile struct {
	TotalSessions int            `json:"total_sessions"`
	DocFreq       map[string]int `json:"doc_freq"`
	SessionIDs    []int64        `json:"session_ids"`
	UpdatedAtUnix int64          `json:"updated_at_unix"`
}

type scoredWord struct {
	word  string
	count int
	score float64
}

func sessionIDFMultiplier(word string, profile *sessionIDFProfile) float64 {
	if profile == nil || profile.TotalSessions < 2 {
		return 1.0
	}
	df := profile.DocFreq[word]
	if df <= 0 {
		return 1.0
	}
	n := float64(profile.TotalSessions)
	ratio := math.Log((n+1.0)/(float64(df)+1.0)) / math.Log(n+1.0)
	if ratio < 0.25 {
		return 0.25
	}
	if ratio > 1.0 {
		return 1.0
	}
	return ratio
}

func scoreWords(counts map[string]int, opts filterOptions, baseline *sessionIDFProfile, applySessionIDF bool) []scoredWord {
	if len(counts) == 0 {
		return nil
	}
	customStop := parseCSVSet(opts.IgnoredWords)
	type candidate struct {
		word  string
		count int
	}
	merged := make(map[string]int, len(counts))
	for rawWord, cnt := range counts {
		if cnt <= 0 {
			continue
		}
		wl := normalizeToken(normalizeApostrophes(rawWord))
		if wl == "" || isFilteredWord(wl, opts, customStop) {
			continue
		}
		merged[wl] += cnt
	}
	if len(merged) == 0 {
		return nil
	}
	candidates := make([]candidate, 0, len(merged))
	for wl, cnt := range merged {
		candidates = append(candidates, candidate{word: wl, count: cnt})
	}

	minCount := opts.MinWordCount
	if minCount > 1 {
		filtered := make([]candidate, 0, len(candidates))
		for _, c := range candidates {
			if c.count >= minCount {
				filtered = append(filtered, c)
			}
		}
		minKeep := min(10, len(candidates))
		if len(filtered) >= minKeep {
			candidates = filtered
		}
	}

	out := make([]scoredWord, 0, len(candidates))
	for _, c := range candidates {
		sc := float64(c.count)
		if opts.WeightCommonWords {
			sc *= commonWordMultiplier(c.word)
		}
		if applySessionIDF && opts.BoostUniqueSession {
			sc *= sessionIDFMultiplier(c.word, baseline)
		}
		out = append(out, scoredWord{
			word:  c.word,
			count: c.count,
			score: sc,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if math.Abs(out[i].score-out[j].score) > 1e-9 {
			return out[i].score > out[j].score
		}
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return out[i].word < out[j].word
	})
	return out
}
