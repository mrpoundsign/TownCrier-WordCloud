package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/mrpoundsign/TownCrier/pkg/pluginsdk"
	"github.com/mrpoundsign/TownCrier/pkg/pluginsdk/ui"
	"github.com/mrpoundsign/TownCrier/pkg/pluginv1"
)

const (
	cloudWidth            = 960.0
	cloudHeight           = 560.0
	minOverlayWidth       = 200
	maxOverlayWidth       = 3840
	minOverlayHeight      = 150
	maxOverlayHeight      = 2160
	overlaySizeModeAuto   = "auto"
	overlaySizeModeCustom = "custom"
	baselineKVKey         = "baseline_idf_v1"
	quickIgnorePlaceholder = "(no words yet)"
)

var pluginVersion = "0.3.0"

var (
	urlRe     = regexp.MustCompile(`https?://\S+`)
	mentionRe = regexp.MustCompile(`(?:^|\s)@\S+`)
	wordRe    = regexp.MustCompile(`[a-zA-Z0-9_']+(?:-[a-zA-Z0-9_']+)*`)
)

var defaultBots = map[string]bool{
	"octothorpebot": true, "streamelements": true, "sery_bot": true,
	"nightbot": true, "streamlabs": true, "fossabot": true,
	"moobot": true, "wizebot": true, "soundalerts": true,
	"botrix": true, "kickbot": true,
}

var (
	fontOnce   sync.Once
	parsedFont *opentype.Font
	faceMu     sync.Mutex
	faceCache  = make(map[int]font.Face)
)

func getFontFace(size int) font.Face {
	fontOnce.Do(func() {
		f, err := opentype.Parse(gobold.TTF)
		if err == nil {
			parsedFont = f
		}
	})
	if parsedFont == nil {
		return nil
	}
	faceMu.Lock()
	defer faceMu.Unlock()
	if face, ok := faceCache[size]; ok {
		return face
	}
	face, err := opentype.NewFace(parsedFont, &opentype.FaceOptions{
		Size:    float64(size),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	faceCache[size] = face
	return face
}

type wordEntry struct {
	Count      int
	NounCount  int
	AdjCount   int
	AdvCount   int
	OtherCount int
	LastSeen   time.Time
}

func (e *wordEntry) addTagged(pos posClass, at time.Time) {
	e.Count++
	switch pos {
	case posNoun:
		e.NounCount++
	case posAdj:
		e.AdjCount++
	case posAdv:
		e.AdvCount++
	default:
		e.OtherCount++
	}
	if at.After(e.LastSeen) {
		e.LastSeen = at
	}
}

func (e *wordEntry) effectiveCount(opts filterOptions) int {
	if e == nil {
		return 0
	}
	if e.NounCount+e.AdjCount+e.AdvCount+e.OtherCount == 0 || normalizeStrictness(opts.FilterStrictness) == strictnessOff {
		return e.Count
	}
	cnt := e.NounCount
	if opts.IncludeAdjectives {
		cnt += e.AdjCount
	}
	if opts.IncludeAdverbs {
		cnt += e.AdvCount
	}
	return cnt
}

type placedWord struct {
	Word    string  `json:"word"`
	Count   int     `json:"count"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Size    int     `json:"size"`
	Weight  string  `json:"weight"`
	Color   string  `json:"color"`
	Opacity float64 `json:"opacity"`
	Rotate  int     `json:"rotate,omitempty"`
}

type overlayPayload struct {
	Width         float64      `json:"width"`
	Height        float64      `json:"height"`
	SizeMode      string       `json:"size_mode,omitempty"`
	TotalMessages int          `json:"total_messages"`
	UniqueWords   int          `json:"unique_words"`
	Words         []placedWord `json:"words"`
}

type svgBox struct {
	x, y, w, h float64
}

type filterOptions struct {
	IgnoreBots         bool
	IgnoreBroadcaster  bool
	IgnoreEmotes       bool
	IgnoreBotCommands  bool
	IgnoreMentions     bool
	IgnoreNames        bool
	IncludeSTT         bool
	IgnoredUsers       string
	IgnoredWords       string
	FilterStrictness   string
	IncludeAdjectives  bool
	IncludeAdverbs     bool
	WeightCommonWords  bool
	BoostUniqueSession bool
	MinWordLength      int
	MinWordCount       int
	OverlaySizeMode    string
	OverlayWidth       int
	OverlayHeight      int
	FadeOverlay        bool
	FadeSeconds        int
	RotateWords        bool
	MaxWords           int
}

type tcFilterLists struct {
	IgnoredPrefixes     []string
	BotCommandTriggers  []string
	CustomBots          map[string]bool
	BroadcasterAccounts map[string]bool
}

type wordCloudPlugin struct {
	pluginsdk.BasePlugin
	host *pluginsdk.Host

	mu            sync.Mutex
	words         map[string]*wordEntry
	seenEventIDs  map[string]struct{}
	seenNames     map[string]struct{}
	totalMessages int
	opts          filterOptions
	tcConfig      tcFilterLists
	lastSaved     string
	rev           uint64

	lastLiveRender time.Time
	lastLivePNG    []byte
	baseline       *sessionIDFProfile
	filteredUnique int

	topWordOptions     []string
	selectedIgnoreWord string

	selectedTab     string
	sessionOptions  []string
	sessionLabelIDs map[string]int64
	selectedSession string
	searchPlatform  string
	searchUser      string
	searchText      string
	searchSummary   string
	lastSearchSVG   []byte
	lastSearchPNG   []byte
}

func (p *wordCloudPlugin) Manifest() *pluginv1.Manifest {
	return &pluginv1.Manifest{
		Uuid:                 "com.github.mrpoundsign.wordcloud",
		Name:                 "Chat Word Cloud",
		Version:              pluginVersion,
		Author:               "mrpoundsign",
		Description:          "Live session chat word cloud with fading SVG OBS overlay, live preview, and historical log search.",
		MinTowncrierVersion:  "0.5.0-beta2",
		ApiVersion:           &pluginv1.ProtocolVersion{Major: 1, Minor: 5, Patch: 0, MinHostMinor: 4},
		MaxMemoryMb:          128,
		RequiredCapabilities: []string{"core.v1", "events.v1", "eventlog.v1", "exports.v1", "ui.v1", "overlay.v1", "overlay.routes.v1", "overlay.widgets.v1", "kv.v1"},
		SubscribedEvents:     []string{"message", "stt_transcript", "stream_offline"},
		Permissions: &pluginv1.Permissions{
			UiViews:          true,
			OverlayBroadcast: true,
			KvStorage:        true,
			ReadEvents:       true,
		},
		Views: []*pluginv1.ViewDescriptor{
			{Id: "main", Title: "Word Cloud", IconName: "cloud", Placement: pluginv1.ViewPlacement_VIEW_PLACEMENT_MAIN_TAB},
		},
		OverlayWidgets: []*pluginv1.OverlayWidgetDescriptor{
			{
				Id:          "wordcloud",
				Name:        "Chat Word Cloud",
				Description: "Live fading SVG chat word cloud overlay",
				IconName:    "cloud",
				EntryAsset:  "index.html",
				DefaultX:    5,
				DefaultY:    55,
				DefaultW:    40,
				DefaultH:    40,
				MinW:        15,
				MinH:        15,
				StyleSchema: []*pluginv1.SettingField{
					{
						Key:     "overlay_size_mode",
						Label:   "Overlay Size Mode",
						Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT,
						Section: "Dimensions",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_StringVal{StringVal: overlaySizeModeAuto},
						},
						Options: []*pluginv1.SelectOption{
							{Label: "Auto (Fit Box / Browser)", Value: overlaySizeModeAuto},
							{Label: "Custom Dimensions", Value: overlaySizeModeCustom},
						},
					},
					{
						Key:      "overlay_width",
						Label:    "Custom Width (px)",
						Type:     pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER,
						Section:  "Dimensions",
						Help:     "Used when Overlay Size Mode is Custom Dimensions.",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_NumberVal{NumberVal: cloudWidth},
						},
						MinValue: minOverlayWidth,
						MaxValue: maxOverlayWidth,
						Step:     10,
					},
					{
						Key:      "overlay_height",
						Label:    "Custom Height (px)",
						Type:     pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER,
						Section:  "Dimensions",
						Help:     "Used when Overlay Size Mode is Custom Dimensions.",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_NumberVal{NumberVal: cloudHeight},
						},
						MinValue: minOverlayHeight,
						MaxValue: maxOverlayHeight,
						Step:     10,
					},
					{
						Key:     "fade_overlay",
						Label:   "Fade Older Words on Overlay",
						Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL,
						Section: "Display",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_BoolVal{BoolVal: false},
						},
					},
					{
						Key:     "fade_seconds",
						Label:   "Overlay Fade Window (seconds)",
						Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER,
						Section: "Display",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 180},
						},
						MinValue: 15,
						MaxValue: 3600,
						Step:     15,
					},
					{
						Key:     "rotate_words",
						Label:   "Rotate Some Words 90°",
						Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL,
						Section: "Display",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true},
						},
					},
					{
						Key:     "max_words",
						Label:   "Max Words",
						Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER,
						Section: "Display",
						DefaultValue: &pluginv1.SettingValue{
							Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 100},
						},
						MinValue: 10,
						MaxValue: 250,
						Step:     10,
					},
				},
			},
		},
		GlobalSettingsSchema: []*pluginv1.SettingField{
			{Key: "ignore_bots", Label: "Ignore Bots", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignore_broadcaster", Label: "Ignore Broadcaster", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignore_emotes", Label: "Ignore Emotes", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignore_bot_commands", Label: "Ignore Bot Commands (TownCrier Config)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignore_mentions", Label: "Ignore @mentions", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignore_names", Label: "Ignore Usernames & First Names", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "include_stt", Label: "Include Voice (STT)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "ignored_users", Label: "Ignored Users (comma-separated)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_StringVal{StringVal: ""}}},
			{Key: "ignored_words", Label: "Ignored Words (comma-separated)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_TEXT, Section: "Filters", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_StringVal{StringVal: "test"}}},
			{
				Key:     "filter_strictness",
				Label:   "Filler Filter Strictness",
				Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT,
				Section: "Interestingness",
				DefaultValue: &pluginv1.SettingValue{
					Kind: &pluginv1.SettingValue_StringVal{StringVal: strictnessStandard},
				},
				Options: []*pluginv1.SelectOption{
					{Label: "Standard", Value: strictnessStandard},
					{Label: "Strict", Value: strictnessStrict},
					{Label: "Off", Value: strictnessOff},
				},
			},
			{Key: "include_adjectives", Label: "Include Adjectives", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "include_adverbs", Label: "Include Adverbs", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: false}}},
			{Key: "weight_common_words", Label: "Down-weight Common English Words", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "boost_unique_session", Label: "Boost Words Unique to This Stream (Session IDF)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: false}}},
			{Key: "min_word_length", Label: "Minimum Word Length", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 3}}, MinValue: 2, MaxValue: 8, Step: 1},
			{Key: "min_word_count", Label: "Minimum Occurrences", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Interestingness", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 1}}, MinValue: 1, MaxValue: 10, Step: 1},
			{
				Key:     "overlay_size_mode",
				Label:   "Overlay Size Mode",
				Type:    pluginv1.SettingFieldType_SETTING_FIELD_TYPE_SELECT,
				Section: "Display",
				DefaultValue: &pluginv1.SettingValue{
					Kind: &pluginv1.SettingValue_StringVal{StringVal: overlaySizeModeAuto},
				},
				Options: []*pluginv1.SelectOption{
					{Label: "Auto (Fit Box / Browser)", Value: overlaySizeModeAuto},
					{Label: "Custom Dimensions", Value: overlaySizeModeCustom},
				},
			},
			{Key: "overlay_width", Label: "Custom Width (px)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: cloudWidth}}, MinValue: minOverlayWidth, MaxValue: maxOverlayWidth, Step: 10},
			{Key: "overlay_height", Label: "Custom Height (px)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: cloudHeight}}, MinValue: minOverlayHeight, MaxValue: maxOverlayHeight, Step: 10},
			{Key: "fade_overlay", Label: "Fade Older Words on Overlay", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: false}}},
			{Key: "fade_seconds", Label: "Overlay Fade Window (seconds)", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 180}}, MinValue: 15, MaxValue: 3600, Step: 15},
			{Key: "rotate_words", Label: "Rotate Some Words 90°", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_BOOL, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_BoolVal{BoolVal: true}}},
			{Key: "max_words", Label: "Max Words", Type: pluginv1.SettingFieldType_SETTING_FIELD_TYPE_NUMBER, Section: "Display", DefaultValue: &pluginv1.SettingValue{Kind: &pluginv1.SettingValue_NumberVal{NumberVal: 100}}, MinValue: 10, MaxValue: 250, Step: 10},
		},
	}
}

func (p *wordCloudPlugin) Init(h *pluginsdk.Host) error {
	p.mu.Lock()
	p.host = h
	p.words = make(map[string]*wordEntry)
	p.seenEventIDs = make(map[string]struct{})
	p.seenNames = make(map[string]struct{})
	p.opts = filterOptions{
		IgnoreBots:         true,
		IgnoreBroadcaster:  true,
		IgnoreEmotes:       true,
		IgnoreBotCommands:  true,
		IgnoreMentions:     true,
		IgnoreNames:        true,
		IncludeSTT:         true,
		IgnoredWords:       "test",
		FilterStrictness:   strictnessStandard,
		IncludeAdjectives:  true,
		IncludeAdverbs:     false,
		WeightCommonWords:  true,
		BoostUniqueSession: false,
		MinWordLength:      3,
		MinWordCount:       1,
		OverlaySizeMode:    overlaySizeModeAuto,
		OverlayWidth:       int(cloudWidth),
		OverlayHeight:      int(cloudHeight),
		FadeOverlay:        false,
		FadeSeconds:        180,
		RotateWords:        true,
		MaxWords:           100,
	}
	p.rev = 1
	p.selectedTab = "live"
	p.selectedIgnoreWord = quickIgnorePlaceholder
	p.sessionOptions = []string{"All Sessions"}
	p.sessionLabelIDs = map[string]int64{"All Sessions": 0}
	p.selectedSession = "All Sessions"
	p.searchPlatform = "All"
	p.searchSummary = "Pick filters and click Generate Word Cloud to query TownCrier's event log."
	p.mu.Unlock()

	if h != nil {
		if settings, err := h.GetGlobalSettings(); err == nil && settings != nil {
			p.applySettings(settings)
		}
		p.refreshTCConfig()
		p.loadCachedBaseline()
		p.mu.Lock()
		boost := p.opts.BoostUniqueSession
		p.mu.Unlock()
		if boost {
			p.refreshSessionBaseline(false)
		}
		p.seedCurrentSession()
	}
	return nil
}

func (p *wordCloudPlugin) seedCurrentSession() {
	p.mu.Lock()
	host := p.host
	p.mu.Unlock()
	if host == nil {
		return
	}
	sessResp, err := host.ListSessions(5)
	if err != nil || sessResp == nil {
		return
	}
	var activeID int64
	for _, s := range sessResp.GetSessions() {
		if s != nil && s.GetId() > 0 && s.GetEndedAtUnixMs() == 0 {
			activeID = s.GetId()
			break
		}
	}
	if activeID == 0 {
		return
	}

	p.mu.Lock()
	opts := p.opts
	tcCfg := p.tcConfig
	p.mu.Unlock()

	const pageSize uint32 = 2000
	var offset uint32
	for {
		resp, qErr := host.QueryEventLogs(&pluginv1.QueryEventLogsRequest{
			SessionId:  activeID,
			KindFilter: "message",
			HideBots:   opts.IgnoreBots,
			ShowStt:    opts.IncludeSTT,
			Limit:      pageSize,
			Offset:     offset,
		})
		if qErr != nil || resp == nil {
			break
		}
		entries := resp.GetEntries()
		if len(entries) > 0 {
			p.mu.Lock()
			p.seedEntriesLocked(entries, opts, tcCfg, time.Now())
			p.mu.Unlock()
		}
		if !resp.GetHasMore() || len(entries) == 0 {
			break
		}
		next := resp.GetNextOffset()
		if next <= offset {
			break
		}
		offset = next
	}

	p.mu.Lock()
	if len(p.words) > 0 {
		p.refreshLivePreviewLocked(time.Now())
	}
	p.mu.Unlock()
}

func (p *wordCloudPlugin) seedEntriesLocked(entries []*pluginv1.EventLogEntry, opts filterOptions, tcCfg tcFilterLists, fallbackNow time.Time) {
	if p.words == nil {
		p.words = make(map[string]*wordEntry)
	}
	if p.seenEventIDs == nil {
		p.seenEventIDs = make(map[string]struct{})
	}
	if p.seenNames == nil {
		p.seenNames = make(map[string]struct{})
	}
	for _, e := range entries {
		if e == nil {
			continue
		}
		isMsg := strings.EqualFold(e.GetKind(), "message")
		isSTT := strings.EqualFold(e.GetKind(), "stt")
		if !isMsg && (!isSTT || !opts.IncludeSTT) {
			continue
		}
		evID := strings.TrimSpace(e.GetId())
		if evID != "" {
			if _, seen := p.seenEventIDs[evID]; seen {
				continue
			}
		}
		var tagged []taggedWord
		if isSTT {
			tagged = extractTaggedWords(e.GetRawText(), nil, opts)
		} else {
			recordSeenUser(p.seenNames, e.GetUserName(), e.GetDisplayName())
			user := normalizedUser(e.GetUserName(), e.GetDisplayName())
			if shouldSkipMessage(user, e.GetChannel(), e.GetRawText(), e.GetOutcome(), false, opts, tcCfg) {
				continue
			}
			tagged = extractTaggedWords(e.GetRawText(), e.GetEmoteSpans(), opts)
		}
		if len(tagged) == 0 {
			continue
		}
		entryTime := fallbackNow
		if ms := e.GetCreatedAtUnixMs(); ms > 0 {
			entryTime = time.UnixMilli(ms)
		}
		hasAllowed := false
		for _, tw := range tagged {
			entry, ok := p.words[tw.word]
			if !ok {
				entry = &wordEntry{}
				p.words[tw.word] = entry
			}
			entry.addTagged(tw.pos, entryTime)
			if posAllowed(tw.pos, opts) {
				hasAllowed = true
			}
		}
		if hasAllowed {
			p.totalMessages++
		}
		if evID != "" {
			p.seenEventIDs[evID] = struct{}{}
		}
	}
}

func (p *wordCloudPlugin) OnGlobalSettings(settings *pluginv1.SettingsMap) error {
	p.applySettings(settings)
	return nil
}

func normalizeOverlaySizeMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case overlaySizeModeCustom, "custom dimensions":
		return overlaySizeModeCustom
	default:
		return overlaySizeModeAuto
	}
}

func overlaySizeModeLabel(mode string) string {
	if normalizeOverlaySizeMode(mode) == overlaySizeModeCustom {
		return "Custom Dimensions"
	}
	return "Auto (Fit Box / Browser)"
}

func clampOverlayDimensions(w, h int) (int, int) {
	if w <= 0 {
		w = int(cloudWidth)
	}
	if h <= 0 {
		h = int(cloudHeight)
	}
	return max(minOverlayWidth, min(maxOverlayWidth, w)), max(minOverlayHeight, min(maxOverlayHeight, h))
}

func (p *wordCloudPlugin) exportDimensionsLocked() (float64, float64) {
	if normalizeOverlaySizeMode(p.opts.OverlaySizeMode) == overlaySizeModeCustom {
		w, h := clampOverlayDimensions(p.opts.OverlayWidth, p.opts.OverlayHeight)
		return float64(w), float64(h)
	}
	return cloudWidth, cloudHeight
}

func (p *wordCloudPlugin) OnOverlayStyleChanged(req *pluginv1.OnOverlayStyleChangedRequest) error {
	if req == nil || req.GetValues() == nil || len(req.GetValues().GetValues()) == 0 {
		return nil
	}
	vals := req.GetValues()
	raw := vals.GetValues()

	p.mu.Lock()
	if _, ok := raw["overlay_size_mode"]; ok {
		p.opts.OverlaySizeMode = normalizeOverlaySizeMode(pluginsdk.GetSettingString(vals, "overlay_size_mode", p.opts.OverlaySizeMode))
	}
	if _, ok := raw["overlay_width"]; ok {
		w := int(math.Round(pluginsdk.GetSettingNumber(vals, "overlay_width", float64(p.opts.OverlayWidth))))
		p.opts.OverlayWidth, _ = clampOverlayDimensions(w, p.opts.OverlayHeight)
	}
	if _, ok := raw["overlay_height"]; ok {
		h := int(math.Round(pluginsdk.GetSettingNumber(vals, "overlay_height", float64(p.opts.OverlayHeight))))
		_, p.opts.OverlayHeight = clampOverlayDimensions(p.opts.OverlayWidth, h)
	}
	if _, ok := raw["fade_overlay"]; ok {
		p.opts.FadeOverlay = pluginsdk.GetSettingBool(vals, "fade_overlay", p.opts.FadeOverlay)
	}
	if _, ok := raw["fade_seconds"]; ok {
		p.opts.FadeSeconds = max(15, min(3600, int(math.Round(pluginsdk.GetSettingNumber(vals, "fade_seconds", float64(p.opts.FadeSeconds))))))
	}
	if _, ok := raw["rotate_words"]; ok {
		p.opts.RotateWords = pluginsdk.GetSettingBool(vals, "rotate_words", p.opts.RotateWords)
	}
	if _, ok := raw["max_words"]; ok {
		p.opts.MaxWords = max(10, min(250, int(math.Round(pluginsdk.GetSettingNumber(vals, "max_words", float64(p.opts.MaxWords))))))
	}
	p.mu.Unlock()

	p.saveOptions()

	p.mu.Lock()
	host := p.host
	var batch *pluginv1.UIPatchBatch
	if len(p.words) > 0 {
		p.refreshLivePreviewLocked(time.Now())
		if host != nil {
			base := p.rev
			p.rev++
			next := p.rev
			batch = ui.PatchBatch("main", base, next,
				ui.SetText("stats_lbl", p.statsText()),
				ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
				ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
				ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
			)
		}
	}
	p.mu.Unlock()

	if host != nil && batch != nil {
		_ = host.SendUIPatch(batch)
	}
	return nil
}

func (p *wordCloudPlugin) applySettings(settings *pluginv1.SettingsMap) {
	if settings == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.opts.IgnoreBots = pluginsdk.GetSettingBool(settings, "ignore_bots", p.opts.IgnoreBots)
	p.opts.IgnoreBroadcaster = pluginsdk.GetSettingBool(settings, "ignore_broadcaster", p.opts.IgnoreBroadcaster)
	p.opts.IgnoreEmotes = pluginsdk.GetSettingBool(settings, "ignore_emotes", p.opts.IgnoreEmotes)
	p.opts.IgnoreBotCommands = pluginsdk.GetSettingBool(settings, "ignore_bot_commands", p.opts.IgnoreBotCommands)
	p.opts.IgnoreMentions = pluginsdk.GetSettingBool(settings, "ignore_mentions", p.opts.IgnoreMentions)
	p.opts.IgnoreNames = pluginsdk.GetSettingBool(settings, "ignore_names", p.opts.IgnoreNames)
	p.opts.IncludeSTT = pluginsdk.GetSettingBool(settings, "include_stt", p.opts.IncludeSTT)
	p.opts.IgnoredUsers = pluginsdk.GetSettingString(settings, "ignored_users", p.opts.IgnoredUsers)
	p.opts.IgnoredWords = pluginsdk.GetSettingString(settings, "ignored_words", p.opts.IgnoredWords)
	p.opts.FilterStrictness = normalizeStrictness(pluginsdk.GetSettingString(settings, "filter_strictness", p.opts.FilterStrictness))
	p.opts.IncludeAdjectives = pluginsdk.GetSettingBool(settings, "include_adjectives", p.opts.IncludeAdjectives)
	p.opts.IncludeAdverbs = pluginsdk.GetSettingBool(settings, "include_adverbs", p.opts.IncludeAdverbs)
	p.opts.WeightCommonWords = pluginsdk.GetSettingBool(settings, "weight_common_words", p.opts.WeightCommonWords)
	p.opts.BoostUniqueSession = pluginsdk.GetSettingBool(settings, "boost_unique_session", p.opts.BoostUniqueSession)
	p.opts.MinWordLength = max(2, min(8, int(pluginsdk.GetSettingNumber(settings, "min_word_length", float64(p.opts.MinWordLength)))))
	p.opts.MinWordCount = max(1, min(10, int(pluginsdk.GetSettingNumber(settings, "min_word_count", float64(p.opts.MinWordCount)))))
	p.opts.OverlaySizeMode = normalizeOverlaySizeMode(pluginsdk.GetSettingString(settings, "overlay_size_mode", p.opts.OverlaySizeMode))
	w := int(math.Round(pluginsdk.GetSettingNumber(settings, "overlay_width", float64(p.opts.OverlayWidth))))
	h := int(math.Round(pluginsdk.GetSettingNumber(settings, "overlay_height", float64(p.opts.OverlayHeight))))
	p.opts.OverlayWidth, p.opts.OverlayHeight = clampOverlayDimensions(w, h)
	p.opts.FadeOverlay = pluginsdk.GetSettingBool(settings, "fade_overlay", p.opts.FadeOverlay)
	p.opts.FadeSeconds = max(15, int(pluginsdk.GetSettingNumber(settings, "fade_seconds", float64(p.opts.FadeSeconds))))
	p.opts.RotateWords = pluginsdk.GetSettingBool(settings, "rotate_words", p.opts.RotateWords)
	p.opts.MaxWords = min(250, max(10, int(pluginsdk.GetSettingNumber(settings, "max_words", float64(p.opts.MaxWords)))))
}

func (p *wordCloudPlugin) loadCachedBaseline() {
	p.mu.Lock()
	host := p.host
	p.mu.Unlock()
	if host == nil {
		return
	}
	data, found, err := host.KVGet(baselineKVKey)
	if err != nil || !found || len(data) == 0 {
		return
	}
	var prof sessionIDFProfile
	if err := json.Unmarshal(data, &prof); err != nil || prof.TotalSessions == 0 {
		return
	}
	if prof.DocFreq == nil {
		prof.DocFreq = make(map[string]int)
	}
	p.mu.Lock()
	p.baseline = &prof
	p.mu.Unlock()
}

func (p *wordCloudPlugin) refreshSessionBaseline(force bool) {
	p.mu.Lock()
	host := p.host
	opts := p.opts
	tcCfg := p.tcConfig
	existing := p.baseline
	p.mu.Unlock()
	if host == nil {
		return
	}
	resp, err := host.ListSessions(20)
	if err != nil || resp == nil {
		return
	}
	endedIDs := make([]int64, 0, 15)
	for _, s := range resp.GetSessions() {
		if s == nil || s.GetId() <= 0 || s.GetEndedAtUnixMs() == 0 {
			continue
		}
		endedIDs = append(endedIDs, s.GetId())
		if len(endedIDs) >= 15 {
			break
		}
	}
	if len(endedIDs) < 2 {
		return
	}
	if !force && existing != nil && slices.Equal(existing.SessionIDs, endedIDs) && time.Since(time.Unix(existing.UpdatedAtUnix, 0)) < 12*time.Hour {
		return
	}

	baseOpts := filterOptions{
		IgnoreBots:        opts.IgnoreBots,
		IgnoreBroadcaster: opts.IgnoreBroadcaster,
		IgnoreEmotes:      opts.IgnoreEmotes,
		IgnoreBotCommands: opts.IgnoreBotCommands,
		IgnoreMentions:    opts.IgnoreMentions,
		IncludeSTT:        opts.IncludeSTT,
		IgnoredUsers:      opts.IgnoredUsers,
		FilterStrictness:  strictnessStandard,
		MinWordLength:     3,
	}

	docFreq := make(map[string]int)
	countedSessions := 0
	for _, sid := range endedIDs {
		qResp, qErr := host.QueryEventLogs(&pluginv1.QueryEventLogsRequest{
			SessionId:  sid,
			KindFilter: "message",
			HideBots:   opts.IgnoreBots,
			ShowStt:    opts.IncludeSTT,
			Limit:      1000,
			Offset:     0,
		})
		if qErr != nil || qResp == nil {
			continue
		}
		sessionCounts := make(map[string]int)
		accumulateEntryWordsWithNames(qResp.GetEntries(), sessionCounts, baseOpts, tcCfg, false, nil)
		if len(sessionCounts) == 0 {
			continue
		}
		countedSessions++
		for w := range sessionCounts {
			docFreq[w]++
		}
	}

	prof := &sessionIDFProfile{
		TotalSessions: countedSessions,
		DocFreq:       docFreq,
		SessionIDs:    endedIDs,
		UpdatedAtUnix: time.Now().Unix(),
	}
	if data, mErr := json.Marshal(prof); mErr == nil {
		_ = host.KVSet(baselineKVKey, data)
	}
	p.mu.Lock()
	p.baseline = prof
	p.mu.Unlock()
}

func (p *wordCloudPlugin) refreshTCConfig() {
	p.mu.Lock()
	host := p.host
	p.mu.Unlock()
	if host == nil {
		return
	}
	resp, err := host.GetChatFilterConfig()
	if err != nil || resp == nil {
		return
	}
	customBots := make(map[string]bool)
	for _, b := range resp.GetCustomBots() {
		if k := strings.ToLower(strings.TrimSpace(b)); k != "" {
			customBots[k] = true
		}
	}
	broadcasters := make(map[string]bool)
	for _, b := range resp.GetBroadcasterAccounts() {
		if k := strings.ToLower(strings.TrimSpace(b)); k != "" {
			broadcasters[k] = true
		}
	}
	p.mu.Lock()
	p.tcConfig = tcFilterLists{
		IgnoredPrefixes:     slices.Clone(resp.GetIgnoredPrefixes()),
		BotCommandTriggers:  slices.Clone(resp.GetBotCommandTriggers()),
		CustomBots:          customBots,
		BroadcasterAccounts: broadcasters,
	}
	p.mu.Unlock()
}

func (p *wordCloudPlugin) Shutdown() error {
	p.saveSnapshot()
	return nil
}

func (p *wordCloudPlugin) OnEvent(ev *pluginv1.StreamEvent) error {
	if ev == nil {
		return nil
	}
	if ev.GetKind() == "stream_offline" {
		p.saveSnapshot()
		p.mu.Lock()
		host := p.host
		base := p.rev
		p.rev++
		next := p.rev
		lbl := p.savedText()
		p.mu.Unlock()
		if host != nil {
			_ = host.SendUIPatch(ui.PatchBatch("main", base, next, ui.SetText("saved_lbl", lbl)))
		}
		return nil
	}
	if ev.GetKind() != "message" {
		return nil
	}

	user := normalizedUser(ev.GetUserName(), ev.GetDisplayName())
	evID := strings.TrimSpace(ev.GetId())

	p.mu.Lock()
	if p.seenNames == nil {
		p.seenNames = make(map[string]struct{})
	}
	recordSeenUser(p.seenNames, ev.GetUserName(), ev.GetDisplayName())
	if evID != "" {
		if _, seen := p.seenEventIDs[evID]; seen {
			p.mu.Unlock()
			return nil
		}
	}
	opts := p.opts
	tcCfg := p.tcConfig
	if shouldSkipMessage(user, ev.GetChannel(), ev.GetText(), "", ev.GetIsBotSignal(), opts, tcCfg) {
		p.mu.Unlock()
		return nil
	}

	tagged := extractTaggedWords(ev.GetText(), ev.GetEmoteSpans(), opts)
	if len(tagged) == 0 {
		p.mu.Unlock()
		return nil
	}

	host, batch := p.recordLiveWordsLocked(tagged, evID, time.Now(), opts)
	p.mu.Unlock()

	if host != nil && batch != nil {
		_ = host.SendUIPatch(batch)
	}
	return nil
}

func (p *wordCloudPlugin) OnVoiceTranscript(ev *pluginv1.VoiceTranscriptEvent) error {
	if ev == nil {
		return nil
	}
	if ev.GetWakeState() == "armed" && len(ev.GetFiredCommands()) == 0 {
		return nil
	}
	evID := strings.TrimSpace(ev.GetId())

	p.mu.Lock()
	if !p.opts.IncludeSTT {
		p.mu.Unlock()
		return nil
	}
	if evID != "" {
		if _, seen := p.seenEventIDs[evID]; seen {
			p.mu.Unlock()
			return nil
		}
	}
	opts := p.opts
	tagged := extractTaggedWords(ev.GetText(), nil, opts)
	if len(tagged) == 0 {
		p.mu.Unlock()
		return nil
	}

	host, batch := p.recordLiveWordsLocked(tagged, evID, time.Now(), opts)
	p.mu.Unlock()

	if host != nil && batch != nil {
		_ = host.SendUIPatch(batch)
	}
	return nil
}

func (p *wordCloudPlugin) recordLiveWordsLocked(tagged []taggedWord, evID string, now time.Time, opts filterOptions) (*pluginsdk.Host, *pluginv1.UIPatchBatch) {
	if p.words == nil {
		p.words = make(map[string]*wordEntry)
	}
	hasAllowed := false
	for _, tw := range tagged {
		entry, ok := p.words[tw.word]
		if !ok {
			entry = &wordEntry{}
			p.words[tw.word] = entry
		}
		entry.addTagged(tw.pos, now)
		if posAllowed(tw.pos, opts) {
			hasAllowed = true
		}
	}
	if hasAllowed {
		p.totalMessages++
	}
	if evID != "" {
		if p.seenEventIDs == nil {
			p.seenEventIDs = make(map[string]struct{})
		}
		p.seenEventIDs[evID] = struct{}{}
	}
	if !hasAllowed {
		return nil, nil
	}

	if now.Sub(p.lastLiveRender) < time.Second {
		return nil, nil
	}
	p.lastLiveRender = now
	p.refreshLivePreviewLocked(now)
	base := p.rev
	p.rev++
	next := p.rev
	return p.host, ui.PatchBatch("main", base, next,
		ui.SetText("stats_lbl", p.statsText()),
		ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
		ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
		ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
	)
}

func (p *wordCloudPlugin) RenderView(viewID string) (*pluginv1.UISnapshot, error) {
	p.refreshSessions()
	p.refreshTCConfig()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rev == 0 {
		p.rev = 1
	}
	if len(p.words) > 0 {
		p.refreshLivePreviewLocked(time.Now())
	}
	return ui.Snapshot(viewID, p.rev, p.buildUI()), nil
}

func (p *wordCloudPlugin) OnUIEvent(ev *pluginv1.UIEvent) (*pluginv1.UIPatchBatch, error) {
	var ops []*pluginv1.UIPatchOp

	switch ev.GetNodeId() {
	case "wc_tabs":
		if ev.GetStringValue() != "" {
			p.mu.Lock()
			p.selectedTab = ev.GetStringValue()
			p.mu.Unlock()
		}
	case "save_live_as_btn":
		p.mu.Lock()
		svg, _ := p.buildLiveWordCloudArtifactsLocked(time.Now())
		p.mu.Unlock()
		if len(svg) == 0 {
			ops = append(ops, ui.Toast("No live session words yet", pluginv1.SemanticTone_TONE_WARNING))
		} else {
			ts := time.Now().Format("20060102-150405")
			ops = append(ops, ui.SaveFile("wordcloud-session-"+ts+".svg", svg, "image/svg+xml"))
		}
	case "save_live_png_btn":
		p.mu.Lock()
		_, pngBytes := p.buildLiveWordCloudArtifactsLocked(time.Now())
		p.mu.Unlock()
		if len(pngBytes) == 0 {
			ops = append(ops, ui.Toast("No live session words yet", pluginv1.SemanticTone_TONE_WARNING))
		} else {
			ts := time.Now().Format("20060102-150405")
			ops = append(ops, ui.SaveFile("wordcloud-session-"+ts+".png", pngBytes, "image/png"))
		}
	case "save_btn":
		p.saveSnapshot()
		p.mu.Lock()
		lbl := p.savedText()
		last := p.lastSaved
		p.mu.Unlock()
		if last != "" {
			ops = append(ops, ui.SetText("saved_lbl", lbl), ui.Toast("Exported to "+last, pluginv1.SemanticTone_TONE_SUCCESS))
		} else {
			ops = append(ops, ui.Toast("No live session words yet", pluginv1.SemanticTone_TONE_WARNING))
		}
	case "reset_btn":
		p.mu.Lock()
		p.words = make(map[string]*wordEntry)
		p.seenEventIDs = make(map[string]struct{})
		p.seenNames = make(map[string]struct{})
		p.totalMessages = 0
		p.lastLivePNG = nil
		p.filteredUnique = 0
		p.topWordOptions = nil
		p.selectedIgnoreWord = quickIgnorePlaceholder
		ops = append(ops,
			ui.SetText("stats_lbl", p.statsText()),
			ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
			ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
			ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
		)
		p.mu.Unlock()
	case "quick_ignore_sel":
		p.mu.Lock()
		if val := ev.GetStringValue(); val != "" {
			p.selectedIgnoreWord = val
		}
		p.mu.Unlock()
	case "quick_ignore_btn":
		p.mu.Lock()
		word := strings.TrimSpace(p.selectedIgnoreWord)
		if word == "" || word == quickIgnorePlaceholder {
			p.mu.Unlock()
			ops = append(ops, ui.Toast("Select a word to ignore", pluginv1.SemanticTone_TONE_WARNING))
			break
		}
		clean := normalizeToken(normalizeApostrophes(word))
		if clean == "" {
			clean = strings.ToLower(word)
		}
		existingSet := parseCSVSet(p.opts.IgnoredWords)
		if !existingSet[clean] {
			trimmed := strings.TrimSpace(p.opts.IgnoredWords)
			if trimmed == "" {
				p.opts.IgnoredWords = clean
			} else {
				p.opts.IgnoredWords = trimmed + ", " + clean
			}
		}
		ignoredVal := p.opts.IgnoredWords
		p.mu.Unlock()

		p.saveOptions()

		p.mu.Lock()
		p.refreshLivePreviewLocked(time.Now())
		ops = append(ops,
			ui.SetText("stats_lbl", p.statsText()),
			ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
			ui.SetForceValue("opt_words", ignoredVal),
			ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
			ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
			ui.Toast("Ignored '"+clean+"'", pluginv1.SemanticTone_TONE_SUCCESS),
		)
		p.mu.Unlock()

	case "opt_bots":
		p.mu.Lock()
		p.opts.IgnoreBots = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_broadcaster":
		p.mu.Lock()
		p.opts.IgnoreBroadcaster = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_emotes":
		p.mu.Lock()
		p.opts.IgnoreEmotes = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_commands":
		p.mu.Lock()
		p.opts.IgnoreBotCommands = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_mentions":
		p.mu.Lock()
		p.opts.IgnoreMentions = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_names":
		p.mu.Lock()
		p.opts.IgnoreNames = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_stt":
		p.mu.Lock()
		p.opts.IncludeSTT = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_users":
		p.mu.Lock()
		p.opts.IgnoredUsers = ev.GetStringValue()
		p.mu.Unlock()
	case "opt_words":
		p.mu.Lock()
		p.opts.IgnoredWords = ev.GetStringValue()
		p.mu.Unlock()
	case "opt_strictness":
		p.mu.Lock()
		p.opts.FilterStrictness = normalizeStrictness(ev.GetStringValue())
		p.mu.Unlock()
	case "opt_include_adj":
		p.mu.Lock()
		p.opts.IncludeAdjectives = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_include_adv":
		p.mu.Lock()
		p.opts.IncludeAdverbs = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_weight_common":
		p.mu.Lock()
		p.opts.WeightCommonWords = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_boost_session":
		p.mu.Lock()
		p.opts.BoostUniqueSession = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_min_len":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			p.opts.MinWordLength = max(2, min(8, n))
			p.mu.Unlock()
		}
	case "opt_min_count":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			p.opts.MinWordCount = max(1, min(10, n))
			p.mu.Unlock()
		}
	case "refresh_baseline_btn":
		p.refreshSessionBaseline(true)
		p.mu.Lock()
		p.refreshLivePreviewLocked(time.Now())
		bSum := p.baselineSummary()
		ops = append(ops,
			ui.SetText("baseline_lbl", bSum),
			ui.SetText("stats_lbl", p.statsText()),
			ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
			ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
			ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
			ui.Toast(bSum, pluginv1.SemanticTone_TONE_ACCENT),
		)
		p.mu.Unlock()
	case "opt_overlay_size_mode":
		p.mu.Lock()
		p.opts.OverlaySizeMode = normalizeOverlaySizeMode(ev.GetStringValue())
		p.mu.Unlock()
	case "opt_overlay_width":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			p.opts.OverlayWidth, _ = clampOverlayDimensions(n, p.opts.OverlayHeight)
			p.mu.Unlock()
		}
	case "opt_overlay_height":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			_, p.opts.OverlayHeight = clampOverlayDimensions(p.opts.OverlayWidth, n)
			p.mu.Unlock()
		}
	case "opt_fade_overlay":
		p.mu.Lock()
		p.opts.FadeOverlay = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_rotate_words":
		p.mu.Lock()
		p.opts.RotateWords = ev.GetBoolValue()
		p.mu.Unlock()
	case "opt_fade":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			p.opts.FadeSeconds = max(15, min(3600, n))
			p.mu.Unlock()
		}
	case "opt_max_words":
		if n, err := strconv.Atoi(strings.TrimSpace(ev.GetStringValue())); err == nil {
			p.mu.Lock()
			p.opts.MaxWords = max(10, min(250, n))
			p.mu.Unlock()
		}
	case "refresh_tc_btn":
		p.refreshTCConfig()
		p.mu.Lock()
		ops = append(ops,
			ui.SetText("tc_cfg_lbl", p.tcConfigSummary()),
			ui.Toast("Synced bot commands & accounts from TownCrier config", pluginv1.SemanticTone_TONE_ACCENT),
		)
		p.mu.Unlock()
	case "save_opts_btn":
		p.saveOptions()
		p.mu.Lock()
		needBaseline := p.opts.BoostUniqueSession && p.baseline == nil
		p.mu.Unlock()
		if needBaseline {
			p.refreshSessionBaseline(false)
		}
		p.mu.Lock()
		p.refreshLivePreviewLocked(time.Now())
		ops = append(ops,
			ui.SetText("baseline_lbl", p.baselineSummary()),
			ui.SetText("stats_lbl", p.statsText()),
			ui.ReplaceNode("live_preview", p.buildLivePreviewNode()),
			ui.SetOptions("quick_ignore_sel", p.quickIgnoreSelectOptions()),
			ui.SetValue("quick_ignore_sel", p.selectedIgnoreWord),
			ui.Toast("Word Cloud options saved", pluginv1.SemanticTone_TONE_SUCCESS),
		)
		p.mu.Unlock()

	case "refresh_sessions_btn":
		p.refreshSessions()
		p.mu.Lock()
		ops = append(ops,
			ui.SetOptions("search_session_sel", p.sessionOptions),
			ui.SetValue("search_session_sel", p.selectedSession),
			ui.Toast(fmt.Sprintf("Loaded %d sessions", max(0, len(p.sessionOptions)-1)), pluginv1.SemanticTone_TONE_ACCENT),
		)
		p.mu.Unlock()
	case "search_session_sel":
		p.mu.Lock()
		if val := ev.GetStringValue(); val != "" {
			p.selectedSession = val
		}
		p.mu.Unlock()
	case "search_platform_sel":
		p.mu.Lock()
		if val := ev.GetStringValue(); val != "" {
			p.searchPlatform = val
		}
		p.mu.Unlock()
	case "search_user_input":
		p.mu.Lock()
		p.searchUser = ev.GetStringValue()
		p.mu.Unlock()
	case "search_text_input":
		p.mu.Lock()
		p.searchText = ev.GetStringValue()
		p.mu.Unlock()
	case "generate_cloud_btn":
		ops = append(ops, p.generateSearchCloudOps()...)
	case "save_search_btn":
		ops = append(ops, p.saveSearchCloudOps(false)...)
	case "save_search_png_btn":
		ops = append(ops, p.saveSearchCloudOps(true)...)
	}

	p.mu.Lock()
	base := p.rev
	p.rev++
	next := p.rev
	if len(ops) == 0 {
		ops = append(ops, ui.SetText("stats_lbl", p.statsText()))
	}
	batch := ui.PatchBatch("main", base, next, ops...)
	host := p.host
	p.mu.Unlock()

	if host != nil {
		_ = host.SendUIPatch(batch)
	}
	return batch, nil
}

func (p *wordCloudPlugin) saveOptions() {
	p.mu.Lock()
	host := p.host
	opts := p.opts
	p.mu.Unlock()
	if host == nil {
		return
	}
	m := pluginsdk.EnsureSettingsMap(nil)
	pluginsdk.SetSettingBool(m, "ignore_bots", opts.IgnoreBots)
	pluginsdk.SetSettingBool(m, "ignore_broadcaster", opts.IgnoreBroadcaster)
	pluginsdk.SetSettingBool(m, "ignore_emotes", opts.IgnoreEmotes)
	pluginsdk.SetSettingBool(m, "ignore_bot_commands", opts.IgnoreBotCommands)
	pluginsdk.SetSettingBool(m, "ignore_mentions", opts.IgnoreMentions)
	pluginsdk.SetSettingBool(m, "ignore_names", opts.IgnoreNames)
	pluginsdk.SetSettingBool(m, "include_stt", opts.IncludeSTT)
	pluginsdk.SetSettingString(m, "ignored_users", opts.IgnoredUsers)
	pluginsdk.SetSettingString(m, "ignored_words", opts.IgnoredWords)
	pluginsdk.SetSettingString(m, "filter_strictness", normalizeStrictness(opts.FilterStrictness))
	pluginsdk.SetSettingBool(m, "include_adjectives", opts.IncludeAdjectives)
	pluginsdk.SetSettingBool(m, "include_adverbs", opts.IncludeAdverbs)
	pluginsdk.SetSettingBool(m, "weight_common_words", opts.WeightCommonWords)
	pluginsdk.SetSettingBool(m, "boost_unique_session", opts.BoostUniqueSession)
	pluginsdk.SetSettingNumber(m, "min_word_length", float64(opts.MinWordLength))
	pluginsdk.SetSettingNumber(m, "min_word_count", float64(opts.MinWordCount))
	pluginsdk.SetSettingString(m, "overlay_size_mode", normalizeOverlaySizeMode(opts.OverlaySizeMode))
	ow, oh := clampOverlayDimensions(opts.OverlayWidth, opts.OverlayHeight)
	pluginsdk.SetSettingNumber(m, "overlay_width", float64(ow))
	pluginsdk.SetSettingNumber(m, "overlay_height", float64(oh))
	pluginsdk.SetSettingBool(m, "fade_overlay", opts.FadeOverlay)
	pluginsdk.SetSettingNumber(m, "fade_seconds", float64(opts.FadeSeconds))
	pluginsdk.SetSettingBool(m, "rotate_words", opts.RotateWords)
	pluginsdk.SetSettingNumber(m, "max_words", float64(opts.MaxWords))
	_ = host.SaveGlobalSettings(m)
}

func (p *wordCloudPlugin) buildUI() *pluginv1.UINode {
	liveTab := ui.Tab("live", "Live Session", "cloud",
		ui.VBox("live_root",
			ui.Text("stats_lbl", p.statsText(), ui.WithBold()),
			ui.HBox("live_actions",
				ui.Button("save_live_as_btn", "Save SVG As...", ui.WithImportance(pluginv1.ButtonImportance_BUTTON_IMPORTANCE_HIGH)),
				ui.Button("save_live_png_btn", "Save PNG As..."),
				ui.Button("save_btn", "Auto-Save to Exports"),
				ui.Button("reset_btn", "Reset Session"),
			),
			ui.HBox("quick_ignore_row",
				ui.Text("quick_ignore_lbl", "Quick Ignore:"),
				ui.Select("quick_ignore_sel", p.quickIgnoreSelectOptions(), p.selectedIgnoreWord),
				ui.Button("quick_ignore_btn", "Ignore Word"),
			),
			ui.Text("saved_lbl", p.savedText(), ui.WithTone(pluginv1.SemanticTone_TONE_MUTED)),
			p.buildLivePreviewNode(),
		),
	)

	searchTab := ui.Tab("search", "Log Search", "search",
		ui.VBox("search_root",
			ui.Grid("search_filters_grid", 2,
				ui.HBox("search_sess_row",
					ui.Select("search_session_sel", p.sessionOptions, p.selectedSession),
					ui.Button("refresh_sessions_btn", "Refresh"),
				),
				ui.Select("search_platform_sel", []string{"All", "twitch", "youtube", "kick", "tiktok", "stt"}, p.searchPlatform),
				ui.TextInput("search_user_input", ui.WithPlaceholder("Filter by username..."), ui.WithValue(p.searchUser)),
				ui.TextInput("search_text_input", ui.WithPlaceholder("Filter by message text..."), ui.WithValue(p.searchText)),
			),
			ui.HBox("search_actions",
				ui.Button("generate_cloud_btn", "Generate Word Cloud", ui.WithImportance(pluginv1.ButtonImportance_BUTTON_IMPORTANCE_HIGH)),
				ui.Button("save_search_btn", "Save SVG As..."),
				ui.Button("save_search_png_btn", "Save PNG As..."),
			),
			ui.Text("search_summary_lbl", p.searchSummary, ui.WithTone(pluginv1.SemanticTone_TONE_MUTED)),
			p.buildSearchPreviewNode(),
		),
	)

	optionsTab := ui.Tab("options", "Options", "settings",
		ui.Scroll("options_scroll",
			ui.VBox("options_root",
				ui.Card("opt_filters_card", "Chat Filters", "Applied to both Live Session capture and Log Search generation.",
					ui.VBox("opt_filters_box",
						ui.Grid("opt_checks_grid", 2,
							ui.Checkbox("opt_bots", "Ignore Bots", p.opts.IgnoreBots),
							ui.Checkbox("opt_broadcaster", "Ignore Broadcaster", p.opts.IgnoreBroadcaster),
							ui.Checkbox("opt_emotes", "Ignore Emotes", p.opts.IgnoreEmotes),
							ui.Checkbox("opt_commands", "Ignore Bot Commands (TownCrier Config)", p.opts.IgnoreBotCommands),
							ui.Checkbox("opt_mentions", "Ignore @mentions", p.opts.IgnoreMentions),
							ui.Checkbox("opt_names", "Ignore Usernames & First Names", p.opts.IgnoreNames),
							ui.Checkbox("opt_stt", "Include Voice (STT)", p.opts.IncludeSTT),
						),
						ui.Text("tc_cfg_lbl", p.tcConfigSummary(), ui.WithWrap(), ui.WithTone(pluginv1.SemanticTone_TONE_MUTED)),
						ui.HBox("opt_tc_row",
							ui.Button("refresh_tc_btn", "Sync TownCrier Config"),
						),
						ui.Separator("opt_sep1"),
						ui.Text("opt_users_lbl", "Ignored Users (comma-separated)"),
						ui.TextInput("opt_users", ui.WithPlaceholder("e.g. user1, user2"), ui.WithValue(p.opts.IgnoredUsers)),
						ui.Text("opt_words_lbl", "Ignored Words (comma-separated)"),
						ui.TextInput("opt_words", ui.WithPlaceholder("e.g. test, testing"), ui.WithValue(p.opts.IgnoredWords)),
					),
				),
				ui.Card("opt_interest_card", "Interestingness & Filler Filtering", "Down-weights everyday English filler and words common across your past streams.",
					ui.VBox("opt_interest_box",
						ui.HBox("opt_strict_row",
							ui.Text("opt_strict_lbl", "Filler Filter Strictness:"),
							ui.Select("opt_strictness", []string{"Standard", "Strict", "Off"}, strictnessLabel(p.opts.FilterStrictness)),
						),
						ui.Grid("opt_interest_checks", 2,
							ui.Checkbox("opt_include_adj", "Include Adjectives", p.opts.IncludeAdjectives),
							ui.Checkbox("opt_include_adv", "Include Adverbs", p.opts.IncludeAdverbs),
							ui.Checkbox("opt_weight_common", "Down-weight Common English Words", p.opts.WeightCommonWords),
							ui.Checkbox("opt_boost_session", "Boost Words Unique to This Stream (Session IDF)", p.opts.BoostUniqueSession),
						),
						ui.Grid("opt_thresh_grid", 2,
							ui.VBox("opt_min_len_box",
								ui.Text("opt_min_len_lbl", "Minimum Word Length (2–8)"),
								ui.TextInput("opt_min_len", ui.WithValue(strconv.Itoa(p.opts.MinWordLength))),
							),
							ui.VBox("opt_min_count_box",
								ui.Text("opt_min_count_lbl", "Minimum Occurrences (1–10)"),
								ui.TextInput("opt_min_count", ui.WithValue(strconv.Itoa(p.opts.MinWordCount))),
							),
						),
						ui.Text("baseline_lbl", p.baselineSummary(), ui.WithWrap(), ui.WithTone(pluginv1.SemanticTone_TONE_MUTED)),
						ui.HBox("opt_baseline_row",
							ui.Button("refresh_baseline_btn", "Rebuild Past-Session Baseline"),
						),
					),
				),
				ui.Card("opt_display_card", "Display & Overlay", "Controls overlay dimensions, fade window, and word count limit.",
					ui.VBox("opt_display_box",
						ui.HBox("opt_size_mode_row",
							ui.Text("opt_size_mode_lbl", "Overlay Size Mode:"),
							ui.Select("opt_overlay_size_mode", []string{"Auto (Fit Box / Browser)", "Custom Dimensions"}, overlaySizeModeLabel(p.opts.OverlaySizeMode)),
						),
						ui.Grid("opt_dim_grid", 2,
							ui.VBox("opt_width_box",
								ui.Text("opt_width_lbl", "Custom Width (200–3840 px)"),
								ui.TextInput("opt_overlay_width", ui.WithValue(strconv.Itoa(p.opts.OverlayWidth))),
							),
							ui.VBox("opt_height_box",
								ui.Text("opt_height_lbl", "Custom Height (150–2160 px)"),
								ui.TextInput("opt_overlay_height", ui.WithValue(strconv.Itoa(p.opts.OverlayHeight))),
							),
						),
						ui.Text("opt_dim_help", "Auto fits the Unified Overlay widget box or the individual OBS Browser Source / browser window. Custom uses the explicit Width × Height for both the overlay and SVG/PNG exports.", ui.WithWrap(), ui.WithTone(pluginv1.SemanticTone_TONE_MUTED)),
						ui.Separator("opt_display_sep"),
						ui.Checkbox("opt_fade_overlay", "Fade older words over time on overlay", p.opts.FadeOverlay),
						ui.Checkbox("opt_rotate_words", "Rotate some words 90°", p.opts.RotateWords),
						ui.Grid("opt_num_grid", 2,
							ui.VBox("opt_fade_box",
								ui.Text("opt_fade_lbl", "Overlay Fade Window (seconds)"),
								ui.TextInput("opt_fade", ui.WithValue(strconv.Itoa(p.opts.FadeSeconds))),
							),
							ui.VBox("opt_max_box",
								ui.Text("opt_max_lbl", "Max Words (10–250)"),
								ui.TextInput("opt_max_words", ui.WithValue(strconv.Itoa(p.opts.MaxWords))),
							),
						),
					),
				),
				ui.HBox("opt_save_row",
					ui.Button("save_opts_btn", "Save Options", ui.WithImportance(pluginv1.ButtonImportance_BUTTON_IMPORTANCE_HIGH)),
				),
			),
		),
	)

	return ui.Tabs("wc_tabs", p.selectedTab, liveTab, searchTab, optionsTab)
}

func (p *wordCloudPlugin) buildLivePreviewNode() *pluginv1.UINode {
	if len(p.lastLivePNG) == 0 {
		return ui.VBox("live_preview",
			ui.EmptyState("live_empty", "Waiting for chat messages", "Words appear here live as chat rolls in, and on the /overlay SVG widget.", "cloud", "", ""),
		)
	}
	return ui.VBox("live_preview",
		ui.ImageBytes("live_img", p.lastLivePNG, 760, 400, ui.WithFillMode(pluginv1.ImageFillMode_IMAGE_FILL_CONTAIN)),
	)
}

func (p *wordCloudPlugin) buildSearchPreviewNode() *pluginv1.UINode {
	if len(p.lastSearchPNG) == 0 {
		return ui.VBox("search_preview",
			ui.EmptyState("search_empty", "No word cloud generated yet", "Choose a session or filter above and click Generate Word Cloud.", "cloud", "", ""),
		)
	}
	return ui.VBox("search_preview",
		ui.ImageBytes("search_img", p.lastSearchPNG, 760, 420, ui.WithFillMode(pluginv1.ImageFillMode_IMAGE_FILL_CONTAIN)),
	)
}

func (p *wordCloudPlugin) refreshSessions() {
	p.mu.Lock()
	host := p.host
	p.mu.Unlock()
	if host == nil {
		return
	}
	resp, err := host.ListSessions(50)
	if err != nil || resp == nil {
		return
	}

	opts := []string{"All Sessions"}
	labelIDs := map[string]int64{"All Sessions": 0}
	for _, s := range resp.GetSessions() {
		started := time.UnixMilli(s.GetStartedAtUnixMs()).Local().Format("2006-01-02 15:04")
		plat := strings.Join(s.GetPlatforms(), "/")
		if plat == "" {
			plat = "stream"
		}
		label := fmt.Sprintf("#%d · %s (%s)", s.GetId(), started, plat)
		opts = append(opts, label)
		labelIDs[label] = s.GetId()
	}

	p.mu.Lock()
	p.sessionOptions = opts
	p.sessionLabelIDs = labelIDs
	if _, ok := labelIDs[p.selectedSession]; !ok {
		p.selectedSession = "All Sessions"
	}
	p.mu.Unlock()
}

func (p *wordCloudPlugin) generateSearchCloudOps() []*pluginv1.UIPatchOp {
	p.refreshTCConfig()

	p.mu.Lock()
	host := p.host
	sessID := p.sessionLabelIDs[p.selectedSession]
	plat := p.searchPlatform
	if plat == "All" {
		plat = ""
	}
	userQuery := strings.TrimSpace(p.searchUser)
	textQuery := strings.TrimSpace(p.searchText)
	opts := p.opts
	tcCfg := p.tcConfig
	baseline := p.baseline
	p.mu.Unlock()

	if host == nil {
		return []*pluginv1.UIPatchOp{ui.Toast("Host unavailable", pluginv1.SemanticTone_TONE_DANGER)}
	}

	const pageSize uint32 = 2000
	counts := make(map[string]int)
	seenNames := make(map[string]struct{})
	msgCount := 0
	var totalMatched int32
	var offset uint32

	kindFilter := "message"
	showSTT := opts.IncludeSTT
	forceIncludeSTT := false
	if strings.EqualFold(plat, "stt") {
		plat = ""
		kindFilter = "stt"
		showSTT = true
		forceIncludeSTT = true
	}

	for {
		resp, err := host.QueryEventLogs(&pluginv1.QueryEventLogsRequest{
			SessionId:  sessID,
			Platform:   plat,
			KindFilter: kindFilter,
			UserQuery:  userQuery,
			TextQuery:  textQuery,
			HideBots:   opts.IgnoreBots,
			ShowStt:    showSTT,
			Limit:      pageSize,
			Offset:     offset,
		})
		if err != nil {
			return []*pluginv1.UIPatchOp{ui.Toast("Query failed: "+err.Error(), pluginv1.SemanticTone_TONE_DANGER)}
		}
		totalMatched = resp.GetTotalCount()
		entries := resp.GetEntries()
		msgCount += accumulateEntryWordsWithNames(entries, counts, opts, tcCfg, forceIncludeSTT, seenNames)

		if !resp.GetHasMore() || len(entries) == 0 {
			break
		}
		next := resp.GetNextOffset()
		if next <= offset {
			break
		}
		offset = next
	}

	ignoredNames := buildIgnoredNameSet(seenNames, opts, tcCfg)
	scored := scoreWordsWithNames(counts, opts, baseline, sessID > 0, ignoredNames)
	p.mu.Lock()
	exportW, exportH := p.exportDimensionsLocked()
	p.mu.Unlock()
	placed := computeScoredWordCloudLayout(scored, nil, time.Time{}, 0, false, opts.MaxWords, opts.RotateWords, exportW, exportH)
	header := fmt.Sprintf("Chat Word Cloud (%d messages · %d unique words)", msgCount, len(scored))
	svgBytes := renderWordCloudSVG(placed, header, exportW, exportH)
	pngBytes := renderWordCloudPNG(placed, header, int(exportW), int(exportH))
	summary := fmt.Sprintf("Matched %d log entries · %d filtered messages · %d unique words", totalMatched, msgCount, len(scored))

	p.mu.Lock()
	p.searchSummary = summary
	p.lastSearchSVG = svgBytes
	p.lastSearchPNG = pngBytes
	preview := p.buildSearchPreviewNode()
	p.mu.Unlock()

	if len(scored) == 0 {
		return []*pluginv1.UIPatchOp{
			ui.SetText("search_summary_lbl", summary),
			ui.ReplaceNode("search_preview", preview),
			ui.Toast("No chat words matched the current filters", pluginv1.SemanticTone_TONE_WARNING),
		}
	}
	return []*pluginv1.UIPatchOp{
		ui.SetText("search_summary_lbl", summary),
		ui.ReplaceNode("search_preview", preview),
	}
}

func (p *wordCloudPlugin) saveSearchCloudOps(asPNG bool) []*pluginv1.UIPatchOp {
	p.mu.Lock()
	svg := p.lastSearchSVG
	pngBytes := p.lastSearchPNG
	p.mu.Unlock()

	ts := time.Now().Format("20060102-150405")
	if asPNG {
		if len(pngBytes) == 0 {
			return []*pluginv1.UIPatchOp{ui.Toast("Generate a word cloud first", pluginv1.SemanticTone_TONE_WARNING)}
		}
		return []*pluginv1.UIPatchOp{ui.SaveFile("wordcloud-search-"+ts+".png", pngBytes, "image/png")}
	}
	if len(svg) == 0 {
		return []*pluginv1.UIPatchOp{ui.Toast("Generate a word cloud first", pluginv1.SemanticTone_TONE_WARNING)}
	}
	return []*pluginv1.UIPatchOp{ui.SaveFile("wordcloud-search-"+ts+".svg", svg, "image/svg+xml")}
}

func (p *wordCloudPlugin) statsText() string {
	fadeStatus := "Fade: Off"
	if p.opts.FadeOverlay {
		fadeStatus = fmt.Sprintf("Fade Window: %ds", p.opts.FadeSeconds)
	}
	unique := p.filteredUnique
	if unique == 0 && len(p.words) > 0 && p.lastLivePNG == nil {
		unique = len(p.words)
	}
	return fmt.Sprintf("Messages: %d · Unique Words: %d · Filter: %s · %s · Max Words: %d",
		p.totalMessages, unique, strictnessLabel(p.opts.FilterStrictness), fadeStatus, p.opts.MaxWords)
}

func (p *wordCloudPlugin) baselineSummary() string {
	if p.baseline == nil || p.baseline.TotalSessions < 2 {
		return "Past-session baseline: waiting for 2+ ended sessions (will auto-build)."
	}
	return fmt.Sprintf("Past-session baseline: %d sessions · %d unique words indexed", p.baseline.TotalSessions, len(p.baseline.DocFreq))
}

func (p *wordCloudPlugin) quickIgnoreSelectOptions() []string {
	if len(p.topWordOptions) == 0 {
		return []string{quickIgnorePlaceholder}
	}
	return slices.Clone(p.topWordOptions)
}

func (p *wordCloudPlugin) tcConfigSummary() string {
	prefixes := strings.Join(p.tcConfig.IgnoredPrefixes, ", ")
	if prefixes == "" {
		prefixes = "(none)"
	}
	triggers := strings.Join(p.tcConfig.BotCommandTriggers, ", ")
	if triggers == "" {
		triggers = "(none)"
	}
	return fmt.Sprintf("TownCrier config — Prefixes: %s | Bot commands: %s", prefixes, triggers)
}

func (p *wordCloudPlugin) savedText() string {
	if p.lastSaved == "" {
		return "Auto-exports .svg to plugins/exports/com.github.mrpoundsign.wordcloud/ when stream ends or app closes."
	}
	return "Last exported: " + p.lastSaved
}

func (p *wordCloudPlugin) refreshLivePreviewLocked(now time.Time) {
	if len(p.words) == 0 {
		p.lastLivePNG = nil
		p.filteredUnique = 0
		p.topWordOptions = nil
		p.selectedIgnoreWord = quickIgnorePlaceholder
		return
	}
	_, pngBytes := p.buildLiveWordCloudArtifactsLocked(now)
	p.lastLivePNG = pngBytes
}

func (p *wordCloudPlugin) buildLiveWordCloudArtifactsLocked(now time.Time) ([]byte, []byte) {
	if len(p.words) == 0 {
		p.filteredUnique = 0
		p.topWordOptions = nil
		p.selectedIgnoreWord = quickIgnorePlaceholder
		return nil, nil
	}
	counts := make(map[string]int, len(p.words))
	lastSeen := make(map[string]time.Time, len(p.words))
	for w, e := range p.words {
		cnt := e.effectiveCount(p.opts)
		if cnt <= 0 {
			continue
		}
		counts[w] = cnt
		lastSeen[w] = e.LastSeen
	}
	ignoredNames := buildIgnoredNameSet(p.seenNames, p.opts, p.tcConfig)
	scored := scoreWordsWithNames(counts, p.opts, p.baseline, true, ignoredNames)
	p.filteredUnique = len(scored)
	limit := min(25, len(scored))
	topWords := make([]string, 0, limit)
	for i := range limit {
		topWords = append(topWords, scored[i].word)
	}
	p.topWordOptions = topWords
	if len(topWords) == 0 {
		p.selectedIgnoreWord = quickIgnorePlaceholder
		return nil, nil
	}
	if !slices.Contains(topWords, p.selectedIgnoreWord) {
		p.selectedIgnoreWord = topWords[0]
	}

	exportW, exportH := p.exportDimensionsLocked()
	placed := computeScoredWordCloudLayout(scored, lastSeen, now, p.opts.FadeSeconds, false, p.opts.MaxWords, p.opts.RotateWords, exportW, exportH)
	header := fmt.Sprintf("Live Session Word Cloud (%d messages · %d unique words)", p.totalMessages, len(scored))
	return renderWordCloudSVG(placed, header, exportW, exportH), renderWordCloudPNG(placed, header, int(exportW), int(exportH))
}

func (p *wordCloudPlugin) saveSnapshot() {
	p.mu.Lock()
	host := p.host
	if host == nil || len(p.words) == 0 {
		p.mu.Unlock()
		return
	}
	payload := p.buildOverlayPayloadLocked(time.Now(), false)
	svgBytes, _ := p.buildLiveWordCloudArtifactsLocked(time.Now())
	ts := time.Now().Format("20060102-150405")
	p.mu.Unlock()

	var savedPath string
	if len(svgBytes) > 0 {
		if path, err := host.SaveExportFile("wordcloud-session-"+ts+".svg", svgBytes); err == nil {
			savedPath = path
		}
	}
	if data, err := json.Marshal(payload); err == nil {
		_ = host.KVSet("snapshot:"+ts, data)
		_ = host.KVSet("latest_snapshot", data)
	}
	p.mu.Lock()
	if savedPath != "" {
		p.lastSaved = savedPath
	} else {
		p.lastSaved = "KV snapshot:" + ts
	}
	p.mu.Unlock()
}

func (p *wordCloudPlugin) buildOverlayPayloadLocked(now time.Time, applyFade bool) overlayPayload {
	w, h := p.exportDimensionsLocked()
	return p.buildOverlayPayloadWithDimsLocked(now, applyFade, w, h)
}

func (p *wordCloudPlugin) buildOverlayPayloadWithDimsLocked(now time.Time, applyFade bool, width, height float64) overlayPayload {
	counts := make(map[string]int, len(p.words))
	lastSeen := make(map[string]time.Time, len(p.words))
	for w, e := range p.words {
		cnt := e.effectiveCount(p.opts)
		if cnt <= 0 {
			continue
		}
		counts[w] = cnt
		lastSeen[w] = e.LastSeen
	}
	ignoredNames := buildIgnoredNameSet(p.seenNames, p.opts, p.tcConfig)
	scored := scoreWordsWithNames(counts, p.opts, p.baseline, true, ignoredNames)
	placed := layoutScoredWords(scored, lastSeen, now, p.opts.FadeSeconds, applyFade, p.opts.MaxWords, p.opts.RotateWords, width, height, 16.0)
	return overlayPayload{
		Width:         width,
		Height:        height,
		SizeMode:      normalizeOverlaySizeMode(p.opts.OverlaySizeMode),
		TotalMessages: p.totalMessages,
		UniqueWords:   len(scored),
		Words:         placed,
	}
}

func parseOverlayDataAssetDims(assetPath string) (w, h int, fixed bool, hasDims bool, ok bool) {
	if assetPath == "data.json" {
		return 0, 0, false, false, true
	}
	if !strings.HasPrefix(assetPath, "data/") || !strings.HasSuffix(assetPath, ".json") {
		return 0, 0, false, false, false
	}
	spec := strings.TrimSuffix(strings.TrimPrefix(assetPath, "data/"), ".json")
	if strings.Contains(spec, "/") {
		return 0, 0, false, false, false
	}
	if after, found := strings.CutPrefix(spec, "fixed-"); found {
		fixed = true
		spec = after
	}
	parts := strings.Split(spec, "x")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return 0, 0, false, false, false
	}
	pw, errW := strconv.Atoi(parts[0])
	ph, errH := strconv.Atoi(parts[1])
	if errW != nil || errH != nil || pw <= 0 || ph <= 0 {
		return 0, 0, false, false, false
	}
	cw, ch := clampOverlayDimensions(pw, ph)
	return cw, ch, fixed, true, true
}

func (p *wordCloudPlugin) GetOverlayAsset(assetPath string) (string, []byte, bool, error) {
	if reqW, reqH, fixed, hasDims, ok := parseOverlayDataAssetDims(assetPath); ok {
		p.mu.Lock()
		w, h := cloudWidth, cloudHeight
		switch {
		case fixed:
			w, h = float64(reqW), float64(reqH)
		case normalizeOverlaySizeMode(p.opts.OverlaySizeMode) == overlaySizeModeCustom:
			cw, ch := clampOverlayDimensions(p.opts.OverlayWidth, p.opts.OverlayHeight)
			w, h = float64(cw), float64(ch)
		case hasDims:
			w, h = float64(reqW), float64(reqH)
		}
		payload := p.buildOverlayPayloadWithDimsLocked(time.Now(), p.opts.FadeOverlay && p.opts.FadeSeconds > 0, w, h)
		p.mu.Unlock()
		b, err := json.Marshal(payload)
		return "application/json; charset=utf-8", b, true, err
	}
	switch assetPath {
	case "search.svg":
		p.mu.Lock()
		svg := p.lastSearchSVG
		p.mu.Unlock()
		if len(svg) == 0 {
			return "", nil, false, nil
		}
		return "image/svg+xml; charset=utf-8", svg, true, nil
	case "index.html", "":
		return "text/html; charset=utf-8", []byte(overlayHTML), true, nil
	default:
		return "", nil, false, nil
	}
}

func normalizedUser(userName, displayName string) string {
	u := strings.ToLower(strings.TrimSpace(userName))
	if u == "" {
		u = strings.ToLower(strings.TrimSpace(displayName))
	}
	return u
}

func parseCSVSet(raw string) map[string]bool {
	out := make(map[string]bool)
	for part := range strings.FieldsFuncSeq(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		if clean := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "@")); clean != "" {
			out[clean] = true
		}
	}
	return out
}

func shouldSkipMessage(user, channel, rawText, outcome string, isBotSignal bool, opts filterOptions, tcCfg tcFilterLists) bool {
	if opts.IgnoreBots {
		if isBotSignal || outcome == "dropped_bot" || defaultBots[user] || tcCfg.CustomBots[user] {
			return true
		}
	}
	if opts.IgnoreBroadcaster && user != "" {
		if strings.EqualFold(user, strings.TrimSpace(channel)) || tcCfg.BroadcasterAccounts[user] {
			return true
		}
	}
	if user != "" {
		ignoredUsers := parseCSVSet(opts.IgnoredUsers)
		if ignoredUsers[user] {
			return true
		}
	}

	text := strings.TrimSpace(rawText)
	if text == "" {
		return true
	}
	if opts.IgnoreBotCommands {
		if outcome == "dropped_bot_command" {
			return true
		}
		lower := strings.ToLower(text)
		for _, pref := range tcCfg.IgnoredPrefixes {
			p := strings.ToLower(strings.TrimSpace(pref))
			if p != "" && strings.HasPrefix(lower, p) {
				return true
			}
		}
		firstWord := lower
		if idx := strings.IndexAny(lower, " \t\r\n"); idx >= 0 {
			firstWord = lower[:idx]
		}
		for _, trig := range tcCfg.BotCommandTriggers {
			t := strings.ToLower(strings.TrimSpace(trig))
			if t != "" && firstWord == t {
				return true
			}
		}
	}
	return false
}

func stripEmoteSpans(text string, spans []*pluginv1.EmoteSpan) string {
	if len(spans) == 0 {
		return text
	}
	runes := []rune(text)
	totalRunes := len(runes)
	sorted := make([]*pluginv1.EmoteSpan, len(spans))
	copy(sorted, spans)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].GetStart() > sorted[j].GetStart()
	})
	for _, sp := range sorted {
		start := int(sp.GetStart())
		end := int(sp.GetEnd())
		if start < 0 || end > totalRunes || start >= end {
			continue
		}
		runes = append(runes[:start], runes[end:]...)
		totalRunes = len(runes)
	}
	return string(runes)
}

func accumulateEntryWords(entries []*pluginv1.EventLogEntry, counts map[string]int, opts filterOptions, tcCfg tcFilterLists, forceIncludeSTT bool) int {
	return accumulateEntryWordsWithNames(entries, counts, opts, tcCfg, forceIncludeSTT, nil)
}

func accumulateEntryWordsWithNames(entries []*pluginv1.EventLogEntry, counts map[string]int, opts filterOptions, tcCfg tcFilterLists, forceIncludeSTT bool, seenNames map[string]struct{}) int {
	msgCount := 0
	for _, e := range entries {
		if e == nil {
			continue
		}
		isMsg := strings.EqualFold(e.GetKind(), "message")
		isSTT := strings.EqualFold(e.GetKind(), "stt")
		if !isMsg && (!isSTT || (!opts.IncludeSTT && !forceIncludeSTT)) {
			continue
		}
		var words []string
		if isSTT {
			words = extractFilteredWords(e.GetRawText(), nil, opts)
		} else {
			recordSeenUser(seenNames, e.GetUserName(), e.GetDisplayName())
			user := normalizedUser(e.GetUserName(), e.GetDisplayName())
			if shouldSkipMessage(user, e.GetChannel(), e.GetRawText(), e.GetOutcome(), false, opts, tcCfg) {
				continue
			}
			words = extractFilteredWords(e.GetRawText(), e.GetEmoteSpans(), opts)
		}
		if len(words) == 0 {
			continue
		}
		for _, wl := range words {
			counts[wl]++
		}
		msgCount++
	}
	return msgCount
}

func shouldRotateWord(word string, idx int, tw, maxVertH float64) bool {
	if idx == 0 || tw > maxVertH {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(word))
	return h.Sum32()%100 < 30
}

func computeWordCloudLayout(counts map[string]int, lastSeen map[string]time.Time, now time.Time, fadeSeconds int, applyFade bool, maxWords int, width, height float64) []placedWord {
	scored := scoreWords(counts, filterOptions{FilterStrictness: strictnessOff, MinWordLength: 1}, nil, false)
	return computeScoredWordCloudLayout(scored, lastSeen, now, fadeSeconds, applyFade, maxWords, true, width, height)
}

func computeScoredWordCloudLayout(scored []scoredWord, lastSeen map[string]time.Time, now time.Time, fadeSeconds int, applyFade bool, maxWords int, rotateWords bool, width, height float64) []placedWord {
	return layoutScoredWords(scored, lastSeen, now, fadeSeconds, applyFade, maxWords, rotateWords, width, height, 40.0)
}

func layoutScoredWords(scored []scoredWord, lastSeen map[string]time.Time, now time.Time, fadeSeconds int, applyFade bool, maxWords int, rotateWords bool, width, height, topMargin float64) []placedWord {
	if len(scored) == 0 {
		return nil
	}
	if maxWords <= 0 {
		maxWords = 100
	}
	list := scored
	if len(list) > maxWords {
		list = list[:maxWords]
	}

	padX := min(20.0, width*0.05)
	padBottom := min(20.0, height*0.05)
	padTop := min(topMargin, height*0.15)
	if topMargin >= 40.0 && height >= 260.0 {
		padTop = 40.0
	}
	availW := max(40.0, width-2*padX)
	availH := max(40.0, height-padTop-padBottom)
	cx, cy := padX+availW/2, padTop+availH/2
	halfW, halfH := availW/2, availH/2

	refDim := math.Sqrt(width * height)
	defaultRef := math.Sqrt(cloudWidth * cloudHeight)
	scale := max(0.55, min(1.75, refDim/defaultRef))
	maxFont := min(int(math.Round(68*scale)), max(18, int(min(availW, availH)*0.38)))
	minFont := max(11, min(int(math.Round(16*scale)), maxFont-4))
	fontRange := float64(maxFont - minFont)

	palette := []string{"#38BDF8", "#F8FAFC", "#34D399", "#A78BFA", "#FBBF24", "#F472B6", "#60A5FA"}
	var placedBoxes []svgBox
	out := make([]placedWord, 0, len(list))

	maxScore := list[0].score
	minScore := list[len(list)-1].score
	denom := math.Log(maxScore+1) - math.Log(minScore+1)
	if denom < 1e-6 {
		denom = 1
	}
	fadeWin := float64(fadeSeconds)
	if fadeWin <= 0 {
		fadeWin = 180
	}

	measureWord := func(word string, size int) (float64, float64) {
		tw := float64(len(word)) * float64(size) * 0.58
		if face := getFontFace(size); face != nil {
			adv := font.MeasureString(face, word)
			tw = max(tw*0.7, float64(adv.Round()))
		}
		return tw, float64(size) * 0.95
	}

	for idx, it := range list {
		norm := (math.Log(it.score+1) - math.Log(minScore+1)) / denom
		fontSize := minFont + int(norm*fontRange)
		tw, th := measureWord(it.word, fontSize)
		if tw > availW && fontSize > 10 {
			shrunk := max(10, int(float64(fontSize)*(availW/tw)*0.92))
			if shrunk < fontSize {
				fontSize = shrunk
				tw, th = measureWord(it.word, fontSize)
			}
		}

		opacity := 1.0
		if applyFade && lastSeen != nil {
			age := now.Sub(lastSeen[it.word]).Seconds()
			if age > 0 {
				opacity = math.Max(0.35, 1.0-(age/fadeWin))
			}
		}

		weight := "400"
		if fontSize >= 32 {
			weight = "700"
		} else if fontSize >= 22 {
			weight = "600"
		}

		orientations := []int{0}
		if rotateWords && availH >= 120 && shouldRotateWord(it.word, idx, tw, availH) {
			orientations = []int{-90, 0}
		}

		placed := false
		for _, rot := range orientations {
			bw, bh := tw, th
			if rot == -90 {
				bw, bh = th, tw
			}
			const maxSteps = 2400
			for step := range maxSteps {
				frac := float64(step) / float64(maxSteps)
				angle := float64(idx)*0.7 + float64(step)*0.25
				x := cx + (frac*halfW*1.15)*math.Cos(angle) - bw/2
				y := cy + (frac*halfH*1.15)*math.Sin(angle) - bh/2
				if x >= padX && x+bw <= width-padX && y >= padTop && y+bh <= height-padBottom {
					if !svgOverlaps(x, y, bw, bh, placedBoxes) {
						placedBoxes = append(placedBoxes, svgBox{x, y, bw, bh})
						anchorX := x + tw/2
						anchorY := y + th*0.82
						if rot == -90 {
							anchorX = x + th*0.82
							anchorY = y + tw/2
						}
						out = append(out, placedWord{
							Word:    it.word,
							Count:   it.count,
							X:       anchorX,
							Y:       anchorY,
							Size:    fontSize,
							Weight:  weight,
							Color:   palette[idx%len(palette)],
							Opacity: math.Round(opacity*100) / 100,
							Rotate:  rot,
						})
						placed = true
						break
					}
				}
			}
			if placed {
				break
			}
		}
	}
	return out
}

func renderWordCloudSVG(placed []placedWord, header string, width, height float64) []byte {
	if len(placed) == 0 {
		return nil
	}
	var elems strings.Builder
	for _, pw := range placed {
		var xform string
		if pw.Rotate != 0 {
			xform = fmt.Sprintf(` transform="rotate(%d %.1f %.1f)"`, pw.Rotate, pw.X, pw.Y)
		}
		fmt.Fprintf(&elems,
			`<text x="%.1f" y="%.1f" font-family="Segoe UI, Inter, sans-serif" font-size="%d" font-weight="%s" fill="%s" fill-opacity="%.2f" text-anchor="middle"%s>%s</text>`,
			pw.X, pw.Y, pw.Size, pw.Weight, pw.Color, pw.Opacity, xform, pw.Word,
		)
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">
  <rect width="%.0f" height="%.0f" fill="#0F172A" rx="12"/>
  <text x="24" y="30" font-family="Segoe UI, Inter, sans-serif" font-size="14" font-weight="600" fill="#94A3B8">%s</text>
  %s
</svg>`, width, height, width, height, width, height, header, elems.String())
	return []byte(svg)
}

func renderWordCloudPNG(placed []placedWord, header string, width, height int) []byte {
	if len(placed) == 0 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	bg := color.RGBA{R: 15, G: 23, B: 42, A: 255}
	draw.Draw(img, img.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	if hFace := getFontFace(14); hFace != nil {
		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(color.RGBA{R: 148, G: 163, B: 184, A: 255}),
			Face: hFace,
			Dot:  fixed.P(24, 28),
		}
		d.DrawString(header)
	}

	for _, pw := range placed {
		face := getFontFace(pw.Size)
		if face == nil {
			continue
		}
		col := parseHexRGBA(pw.Color, pw.Opacity)
		if pw.Rotate == -90 {
			drawRotatedWord(img, face, pw.Word, col, pw.X, pw.Y)
			continue
		}
		adv := font.MeasureString(face, pw.Word)
		startX := int(pw.X) - adv.Round()/2
		d := &font.Drawer{
			Dst:  img,
			Src:  image.NewUniform(col),
			Face: face,
			Dot:  fixed.P(startX, int(pw.Y)),
		}
		d.DrawString(pw.Word)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}

func drawRotatedWord(dst *image.RGBA, face font.Face, word string, col color.RGBA, anchorX, anchorY float64) {
	adv := font.MeasureString(face, word)
	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	descent := metrics.Descent.Ceil()
	sw := adv.Round() + 8
	sh := ascent + descent + 4
	if sw <= 0 || sh <= 0 {
		return
	}
	scratch := image.NewRGBA(image.Rect(0, 0, sw, sh))
	syBase := ascent + 2
	d := &font.Drawer{
		Dst:  scratch,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(4, syBase),
	}
	d.DrawString(word)

	sxMid := 4 + adv.Round()/2
	ax := int(math.Round(anchorX))
	ay := int(math.Round(anchorY))
	dstBounds := dst.Bounds()
	for sy := range sh {
		dy := sy - syBase
		tx := ax + dy
		if tx < dstBounds.Min.X || tx >= dstBounds.Max.X {
			continue
		}
		for sx := range sw {
			c := scratch.RGBAAt(sx, sy)
			if c.A == 0 {
				continue
			}
			ty := ay - (sx - sxMid)
			if ty < dstBounds.Min.Y || ty >= dstBounds.Max.Y {
				continue
			}
			if c.A == 255 {
				dst.SetRGBA(tx, ty, c)
				continue
			}
			bg := dst.RGBAAt(tx, ty)
			invA := uint32(255 - c.A)
			dst.SetRGBA(tx, ty, color.RGBA{
				R: uint8(min(255, uint32(c.R)+uint32(bg.R)*invA/255)),
				G: uint8(min(255, uint32(c.G)+uint32(bg.G)*invA/255)),
				B: uint8(min(255, uint32(c.B)+uint32(bg.B)*invA/255)),
				A: uint8(min(255, uint32(c.A)+uint32(bg.A)*invA/255)),
			})
		}
	}
}

func parseHexRGBA(hexStr string, opacity float64) color.RGBA {
	c := color.RGBA{R: 248, G: 250, B: 252, A: 255}
	if len(hexStr) == 7 && hexStr[0] == '#' {
		if v, err := strconv.ParseUint(hexStr[1:], 16, 32); err == nil {
			c.R = uint8((v >> 16) & 0xff)
			c.G = uint8((v >> 8) & 0xff)
			c.B = uint8(v & 0xff)
		}
	}
	alpha := uint8(math.Round(max(0.0, min(1.0, opacity)) * 255.0))
	c.A = alpha
	return c
}

func svgOverlaps(x, y, w, h float64, boxes []svgBox) bool {
	const pad = 4.0
	for _, b := range boxes {
		if !(x+w+pad < b.x || x-pad > b.x+b.w || y+h+pad < b.y || y-pad > b.y+b.h) {
			return true
		}
	}
	return false
}

const overlayHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8"/>
<title>TownCrier Chat Word Cloud</title>
<style>
  html, body { margin: 0; padding: 0; width: 100%; height: 100%; background: transparent; overflow: hidden; }
  svg { width: 100%; height: 100%; display: block; }
  text {
    font-family: "Segoe UI", Inter, system-ui, sans-serif;
    paint-order: stroke fill;
    stroke: rgba(15, 23, 42, 0.90);
    stroke-width: 0.08em;
    stroke-linejoin: round;
    filter: drop-shadow(0 2px 6px rgba(15, 23, 42, 0.90));
    transition: opacity 1.2s ease, font-size 0.5s ease;
  }
</style>
</head>
<body>
<svg id="cloud" viewBox="0 0 960 560" preserveAspectRatio="xMidYMid meet"><g id="words"></g></svg>
<script>
const SVG_NS = "http://www.w3.org/2000/svg";
const BASE_PATH = "/plugins/com.github.mrpoundsign.wordcloud/overlay/";
const params = new URLSearchParams(window.location.search);
const token = params.get("token") || "";
function parseDimParam(a, b) {
  const raw = params.get(a) || params.get(b) || "";
  const n = parseInt(raw, 10);
  return Number.isFinite(n) && n > 0 ? n : 0;
}
function clampDim(v, minV, maxV) {
  return Math.max(minV, Math.min(maxV, v));
}
const fixedW = parseDimParam("w", "width");
const fixedH = parseDimParam("h", "height");
const hasFixedDims = fixedW > 0 && fixedH > 0;
function buildDataURL() {
  let asset;
  if (hasFixedDims) {
    const fw = clampDim(fixedW, 200, 3840);
    const fh = clampDim(fixedH, 150, 2160);
    asset = "data/fixed-" + fw + "x" + fh + ".json";
  } else {
    const rawW = Math.round(window.innerWidth || document.documentElement.clientWidth || 960);
    const rawH = Math.round(window.innerHeight || document.documentElement.clientHeight || 560);
    const vw = clampDim(Math.round(rawW / 8) * 8, 200, 3840);
    const vh = clampDim(Math.round(rawH / 8) * 8, 150, 2160);
    asset = "data/" + vw + "x" + vh + ".json";
  }
  return BASE_PATH + asset + (token ? ("?token=" + encodeURIComponent(token)) : "");
}
let resizeTimer = null;
function scheduleRefresh() {
  if (resizeTimer) clearTimeout(resizeTimer);
  resizeTimer = setTimeout(refresh, 150);
}
window.addEventListener("resize", scheduleRefresh);
if (typeof ResizeObserver !== "undefined") {
  try {
    new ResizeObserver(scheduleRefresh).observe(document.documentElement);
  } catch (e) {}
}
async function refresh() {
  try {
    const res = await fetch(buildDataURL(), { cache: "no-store" });
    if (!res.ok) return;
    const data = await res.json();
    const canvasW = data.width || 960;
    const canvasH = data.height || 560;
    const svg = document.getElementById("cloud");
    const group = document.getElementById("words");
    const existing = new Map();
    for (const el of Array.from(group.querySelectorAll("text[data-word]"))) {
      existing.set(el.getAttribute("data-word"), el);
    }
    const seen = new Set();
    for (const item of (data.words || [])) {
      seen.add(item.word);
      let el = existing.get(item.word);
      if (!el) {
        el = document.createElementNS(SVG_NS, "text");
        el.setAttribute("data-word", item.word);
        el.setAttribute("text-anchor", "middle");
        el.textContent = item.word;
        group.appendChild(el);
      }
      el.setAttribute("x", item.x.toFixed(1));
      el.setAttribute("y", item.y.toFixed(1));
      if (item.rotate) {
        el.setAttribute("transform", "rotate(" + item.rotate + " " + item.x.toFixed(1) + " " + item.y.toFixed(1) + ")");
      } else {
        el.removeAttribute("transform");
      }
      el.setAttribute("font-size", item.size);
      el.setAttribute("font-weight", item.weight || "700");
      el.setAttribute("fill", item.color || "#38BDF8");
      el.style.opacity = item.opacity;
    }
    for (const [word, el] of existing.entries()) {
      if (!seen.has(word)) el.remove();
    }
    if (seen.size > 0) {
      const bb = group.getBBox();
      if (bb && bb.width > 0 && bb.height > 0) {
        const pad = Math.max(12, Math.min(24, Math.min(canvasW, canvasH) * 0.04));
        const minW = canvasW * 0.375;
        const minH = canvasH * 0.375;
        let bw = Math.max(minW, bb.width + pad * 2);
        let bh = Math.max(minH, bb.height + pad * 2);
        const aspect = canvasW / canvasH;
        if (bw / bh < aspect) {
          bw = bh * aspect;
        } else {
          bh = bw / aspect;
        }
        bw = Math.min(canvasW, bw);
        bh = Math.min(canvasH, bh);
        const cx = bb.x + bb.width / 2;
        const cy = bb.y + bb.height / 2;
        svg.setAttribute("viewBox", (cx - bw / 2).toFixed(1) + " " + (cy - bh / 2).toFixed(1) + " " + bw.toFixed(1) + " " + bh.toFixed(1));
        return;
      }
    }
    svg.setAttribute("viewBox", "0 0 " + canvasW + " " + canvasH);
  } catch (e) {}
}
refresh();
setInterval(refresh, 1500);
</script>
</body>
</html>`

func init() {
	pluginsdk.Register(&wordCloudPlugin{})
}

func main() {
	_ = pluginsdk.Run()
}
