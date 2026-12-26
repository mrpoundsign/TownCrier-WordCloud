# Changelog

## [Unreleased]

## [0.4.0] - 2026-12-26

### Added
- Pure-Go part-of-speech (POS) filtering via `github.com/jdkato/prose/v3/tag`: keeps nouns (`NN`/`NNS`/`NNP`/`NNPS`) and adjectives (`JJ`/`JJR`/`JJS`) by default while dropping verbs, pronouns, prepositions, conjunctions, determiners, modals, and interjections, with opt-in **Include Adjectives** and **Include Adverbs** toggles that update live clouds retroactively without resetting the session.
- Automatic chatter username and unambiguous first-name filtering (**Ignore Usernames & First Names**, enabled by default), stripping seen chatters' handles, camelCase/delimited name segments, and common first names while preserving non-person proper nouns and dictionary nouns.
- Safe English plural-to-singular noun normalization (`emotes` → `emote`, `summaries` → `summary`, `vultures` → `vulture`, `glitches` → `glitch`) with irregular/invariant protections and co-occurrence merging across singular and plural forms.
- Deterministic 90° vertical word rotation (`rotate_words`, enabled by default) across the Live Session PNG preview/export, SVG export, and live OBS overlay.
- Responsive and custom overlay dimensions (`overlay_size_mode`, `overlay_width`, `overlay_height`): defaults to **Auto (Fit Box / Browser)** so the overlay dynamically matches TownCrier's Unified Overlay widget box or the individual OBS Browser Source/browser window (with optional `?w=&h=` fixed URL overrides), and supports **Custom Dimensions** (`200–3840` × `150–2160` px) shared between the overlay and SVG/PNG exports.
- Exposed overlay dimension and display controls in TownCrier's **OBS & Overlays** panel via `OverlayWidgets[0].StyleSchema` and `OnOverlayStyleChanged` (with empty-map and partial-update guards so saved plugin settings are preserved).
- Dynamic overlay data routes `overlay/data/<w>x<h>.json` and `overlay/data/fixed-<w>x<h>.json` with debounced `resize` / `ResizeObserver` refresh and aspect-preserving auto-zoom `viewBox` framing.

### Changed
- Upgraded word cloud placement to an aspect-aware elliptical spiral with responsive font scaling, a shrink-to-fit safeguard so top words are never dropped on narrow canvases, header-free top padding on the OBS overlay, and scalable `0.08em` text stroke widths.
- Expanded the closed-class English stopword list to catch missing modals (`should`, `ought`), conjunctions (`else`, `though`, `unless`), quantifiers (`more`, `most`, `too`, `very`), directional particles (`down`, `above`, `below`), reflexive/possessive pronouns, contraction variants, spoken hyphenated fillers (`uh-oh`, `mm-hmm`), and filler adverbs.
- Changed **Boost Words Unique to This Stream (Session IDF)** (`boost_unique_session`) to be opt-in (`false` by default) so word sizes reflect actual session frequencies unless cross-session IDF weighting is enabled.

### Fixed
- Preserved real hyphenated compounds (`low-hanging`, `plug-in`, `text-to-speech`, `shout-out`) as single tokens and rejoined broken hyphenated suffixes (`turn-ing` → `turning`) before POS tagging so fragments like `ing` never leak into the word cloud.
- Raised the WASM manifest `MaxMemoryMb` to `128` and configured a `96 MiB` soft WASM GC limit (`debug.SetMemoryLimit`) so POS tagging and PNG rendering never OOM-trap under TownCrier's 32 MB default WASM memory cap.

## [0.3.0] - 2026-12-12

### Added
- Multi-layer filler filtering (`Standard`, `Strict`, and `Off` strictness modes), minimum word length (`2–8`), and minimum occurrence count (`1–10`, with a sparse-cloud fallback) under the new **Interestingness & Filler Filtering** options card.
- Embedded English commonality down-weighting (`weight_common_words`) and cached cross-session IDF distinctiveness boosting (`boost_unique_session`, stored in `baseline_idf_v1` with a **Rebuild Past-Session Baseline** action) so stream-specific topics stand out over everyday filler.
- Live Session **Quick Ignore** word selector and **Ignore Word** button for one-click suppression of unwanted words.

### Fixed
- Normalized curly apostrophes (`’`, `‘`, `` ` ``, `ʼ`), trimmed possessive `'s` suffixes (`printer's` → `printer`), and filtered ordinals (`8th`) plus stretched filler/laugh variants (`soooo`, `yessss`, `hahahaha`, `loooool`, `uhhhh`).
- Applied `Ignored Words` and interestingness filters retroactively at render time across the Live Session preview, overlay `data.json`, and exports without resetting the active session.

## [0.2.0] - 2026-12-09

### Added
- Live and historical **Voice (STT)** word cloud support (`stt_transcript` via TownCrier Plugin API `v1.5.0`, `QueryEventLogs.show_stt`, an **Include Voice (STT)** filter option enabled by default, and an `stt` source filter in Log Search).
- Automatically seed the live session word cloud from the active stream session's logged chat messages on plugin startup or reload (with event-ID deduplication across live events).

### Fixed
- Overlay words no longer fade to near-invisible (`0.08` opacity) by default: word fading is now opt-in (`fade_overlay`, default off) with a `0.35` minimum opacity floor when enabled, and SVG text renders with a dark stroke outline for readability over stream video.
- Overlay `<svg>` now auto-fits its `viewBox` to the bounding box of active words (`getBBox()` + padding) so compact Unified Canvas slots render large, legible text.
- Fixed `OverlayWidgets` default coordinates (`5, 55, 40, 40`, min `15×15`) to use TownCrier's `0–100` percentage scale instead of `0–1` fractions.
- Overlay script now requests `/plugins/com.github.mrpoundsign.wordcloud/overlay/data.json` explicitly and forwards `?token=` from `window.location.search`.

## [0.1.0] - 2026-12-09

### Added
- Initial release of `towncrier-wordcloud.wasm` targeting TownCrier Plugin API `v1.4.0` (`min_towncrier_version: 0.5.0-beta2`).
- Live session PNG preview, **Save SVG As...** / **Save PNG As...** native dialogs, and automatic `.svg` export on `stream_offline` or app shutdown.
- Live fading `<svg>` OBS browser overlay registered via `overlay.widgets.v1`.
- Paginated historical Log Search tab (`eventlog.v1`) and Options tab synced with TownCrier's configured bot commands, `emote_spans`, and bot/broadcaster lists.
