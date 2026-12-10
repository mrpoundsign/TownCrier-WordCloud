# Changelog

## [Unreleased]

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
