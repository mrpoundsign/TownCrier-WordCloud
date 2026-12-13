# Changelog

## [Unreleased]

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
