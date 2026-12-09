# TownCrier Chat Word Cloud

A sandboxed WebAssembly (`wasip1/wasm`) plugin for [TownCrier](https://github.com/mrpoundsign/TownCrier) that generates:

- **Live Session Word Cloud**: Real-time PNG preview inside TownCrier, **Save SVG As...** / **Save PNG As...** dialogs, and automatic `.svg` export on `stream_offline` or app shutdown.
- **Live Fading SVG OBS Overlay**: Transparent `<svg>` overlay widget registered for TownCrier's unified `/overlay` and `/overlay/designer` canvas whose words fade smoothly as chat quiets down.
- **Paginated Historical Log Search**: Queries TownCrier's `eventlog.v1` store across sessions, platforms, users, and message text.
- **TownCrier-Synced Filters**: Respects TownCrier's configured bot command prefixes/triggers (`GetChatFilterConfig`), exact `emote_spans`, known & custom bots, broadcaster accounts, `@mentions`, and custom ignored users/words.

Requires TownCrier `0.5.0-beta2`+ (Plugin API `v1.4.0`).

## Building Locally (WSL / Linux)

```bash
./build.sh all
```

Outputs `build/bin/towncrier-wordcloud.wasm`.

## License

GNU Affero General Public License v3.0 (AGPL-3.0) — see [LICENSE](LICENSE).
