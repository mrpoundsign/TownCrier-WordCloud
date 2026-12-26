### Added
- Pure-Go part-of-speech (POS) filtering via `github.com/jdkato/prose/v3/tag`: keeps nouns (`NN`/`NNS`/`NNP`/`NNPS`) and adjectives (`JJ`/`JJR`/`JJS`) by default while dropping verbs, pronouns, prepositions, conjunctions, determiners, modals, and interjections, with opt-in **Include Adjectives** and **Include Adverbs** toggles that update live clouds retroactively without resetting the session.
- Automatic chatter username and unambiguous first-name filtering (**Ignore Usernames & First Names**, enabled by default), stripping seen chatters' handles, camelCase/delimited name segments, and common first names while preserving non-person proper nouns and dictionary nouns.
- Safe English plural-to-singular noun normalization (`emotes` → `emote`, `summaries` → `summary`, `vultures` → `vulture`, `glitches` → `glitch`) with irregular/invariant protections and co-occurrence merging across singular and plural forms.
- Deterministic 90° vertical word rotation (`rotate_words`, enabled by default) across the Live Session PNG preview/export, SVG export, and live OBS overlay.

### Changed
- Expanded the closed-class English stopword list to catch missing modals (`should`, `ought`), conjunctions (`else`, `though`, `unless`), quantifiers (`more`, `most`, `too`, `very`), directional particles (`down`, `above`, `below`), reflexive/possessive pronouns, contraction variants, spoken hyphenated fillers (`uh-oh`, `mm-hmm`), and filler adverbs.
- Changed **Boost Words Unique to This Stream (Session IDF)** (`boost_unique_session`) to be opt-in (`false` by default) so word sizes reflect actual session frequencies unless cross-session IDF weighting is enabled.

### Fixed
- Preserved real hyphenated compounds (`low-hanging`, `plug-in`, `text-to-speech`, `shout-out`) as single tokens and rejoined broken hyphenated suffixes (`turn-ing` → `turning`) before POS tagging so fragments like `ing` never leak into the word cloud.
- Raised the WASM manifest `MaxMemoryMb` to `128` and configured a `96 MiB` soft WASM GC limit (`debug.SetMemoryLimit`) so POS tagging and PNG rendering never OOM-trap under TownCrier's 32 MB default WASM memory cap.
