### Added
- Responsive and custom overlay dimensions (`overlay_size_mode`, `overlay_width`, `overlay_height`): defaults to **Auto (Fit Box / Browser)** so the overlay dynamically matches TownCrier's Unified Overlay widget box or the individual OBS Browser Source/browser window (with optional `?w=&h=` fixed URL overrides), and supports **Custom Dimensions** (`200–3840` × `150–2160` px) shared between the overlay and SVG/PNG exports.
- Exposed overlay dimension and display controls in TownCrier's **OBS & Overlays** panel via `OverlayWidgets[0].StyleSchema` and `OnOverlayStyleChanged` (with empty-map and partial-update guards so saved plugin settings are preserved).
- Dynamic overlay data routes `overlay/data/<w>x<h>.json` and `overlay/data/fixed-<w>x<h>.json` with debounced `resize` / `ResizeObserver` refresh and aspect-preserving auto-zoom `viewBox` framing.

### Changed
- Upgraded word cloud placement to an aspect-aware elliptical spiral with responsive font scaling, a shrink-to-fit safeguard so top words are never dropped on narrow canvases, header-free top padding on the OBS overlay, and scalable `0.08em` text stroke widths.
