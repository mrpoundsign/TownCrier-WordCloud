package main

import "strings"

var invariantPlurals = map[string]bool{
	"news": true, "series": true, "species": true, "physics": true,
	"politics": true, "economics": true, "mathematics": true, "gymnastics": true,
	"electronics": true, "optics": true, "graphics": true, "analytics": true,
	"metrics": true, "lyrics": true, "pants": true, "jeans": true,
	"shorts": true, "glasses": true, "sunglasses": true, "scissors": true,
	"headphones": true, "earbuds": true, "tweezers": true, "stairs": true,
	"clothes": true, "goods": true, "thanks": true, "congrats": true,
	"kudos": true, "odds": true, "stakes": true, "means": true,
	"headquarters": true, "crossroads": true, "outskirts": true, "premises": true,
	"remains": true, "savings": true, "earnings": true, "belongings": true,
	"surroundings": true, "greetings": true, "chaos": true, "cosmos": true,
	"ethos": true, "pathos": true, "canvas": true, "atlas": true,
	"alias": true, "bias": true, "christmas": true, "texas": true,
	"vegas": true, "macos": true, "ios": true, "bios": true,
	"obs": true, "tts": true, "stt": true, "fps": true,
	"dps": true, "css": true, "rss": true, "aws": true,
	"windows": true, "sims": true, "lens": true, "bus": true,
	"gas": true, "plus": true, "moss": true, "boss": true,
	"tetris": true, "tennis": true, "iris": true, "debris": true,
	"chassis": true, "dice": true,
}

var irregularPlurals = map[string]string{
	// Classic irregulars.
	"children": "child", "men": "man", "women": "woman", "mice": "mouse",
	"geese": "goose", "teeth": "tooth", "feet": "foot", "knives": "knife",
	"wives": "wife", "lives": "life", "wolves": "wolf", "leaves": "leaf",
	"shelves": "shelf", "halves": "half", "loaves": "loaf", "thieves": "thief",
	"calves": "calf", "elves": "elf", "scarves": "scarf", "hooves": "hoof",
	"cacti": "cactus", "octopi": "octopus", "fungi": "fungus", "alumni": "alumnus",
	"radii": "radius", "stimuli": "stimulus", "phenomena": "phenomenon", "criteria": "criterion",
	"indices": "index", "matrices": "matrix", "vertices": "vertex", "analyses": "analysis",
	"bases": "basis", "crises": "crisis", "diagnoses": "diagnosis", "hypotheses": "hypothesis",
	"oases": "oasis", "parentheses": "parenthesis", "synopses": "synopsis", "theses": "thesis",

	// -oes -> -o.
	"potatoes": "potato", "tomatoes": "tomato", "heroes": "hero", "echoes": "echo",
	"volcanoes": "volcano", "mosquitoes": "mosquito", "dominoes": "domino", "mangoes": "mango",
	"torpedoes": "torpedo", "vetoes": "veto", "buffaloes": "buffalo", "cargoes": "cargo",
	"tornadoes": "tornado",

	// -ies words whose singular ends in -ie.
	"movies": "movie", "zombies": "zombie", "cookies": "cookie", "brownies": "brownie",
	"hoodies": "hoodie", "selfies": "selfie", "plushies": "plushie", "beanies": "beanie",
	"sweeties": "sweetie", "cuties": "cutie", "besties": "bestie", "baddies": "baddie",
	"goodies": "goodie", "normies": "normie", "indies": "indie", "pies": "pie",
	"ties": "tie", "lies": "lie",

	// -us / -as / -s + es.
	"buses": "bus", "gases": "gas", "lenses": "lens", "pluses": "plus",
	"quizzes": "quiz", "viruses": "virus", "bonuses": "bonus", "focuses": "focus",
	"statuses": "status", "campuses": "campus", "choruses": "chorus", "circuses": "circus",
	"cactuses": "cactus", "octopuses": "octopus", "walruses": "walrus", "styluses": "stylus",
	"canvases": "canvas", "atlases": "atlas", "aliases": "alias", "biases": "bias",

	// -i / -u + s words.
	"emojis": "emoji", "corgis": "corgi", "wikis": "wiki", "kiwis": "kiwi",
	"taxis": "taxi", "skis": "ski", "minis": "mini", "bikinis": "bikini",
	"martinis": "martini", "zucchinis": "zucchini", "paninis": "panini", "yetis": "yeti",
	"jedis": "jedi", "chilis": "chili", "delis": "deli", "alibis": "alibi",
	"safaris": "safari", "tsunamis": "tsunami", "salamis": "salami", "menus": "menu",
	"gurus": "guru", "emus": "emu", "tofus": "tofu", "haikus": "haiku",
	"tutus": "tutu",
}

func singularizeNoun(w string) string {
	if w == "" || invariantPlurals[w] {
		return w
	}
	if s, ok := irregularPlurals[w]; ok {
		return s
	}
	if len(w) < 4 || !strings.HasSuffix(w, "s") {
		return w
	}
	for _, suf := range []string{"ss", "us", "is", "ics", "ness", "less", "ous", "sis"} {
		if strings.HasSuffix(w, suf) {
			return w
		}
	}
	if len(w) > 4 && strings.HasSuffix(w, "ies") {
		return strings.TrimSuffix(w, "ies") + "y"
	}
	for _, suf := range []string{"shes", "ches", "xes", "zes", "sses"} {
		if strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, "es")
		}
	}
	return strings.TrimSuffix(w, "s")
}
