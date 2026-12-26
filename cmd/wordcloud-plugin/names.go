package main

import (
	"slices"
	"strings"
	"unicode"
)

// commonFirstNamesRaw lists common English given names and nicknames while
// intentionally omitting names that double as regular dictionary nouns,
// adjectives, or verbs (e.g. rose, ruby, summer, river, hunter, penny, grace,
// chase, bill, will, mark, jack, hope, faith, amber, crystal, violet, max).
const commonFirstNamesRaw = `
aaron abigail adam adrian adriana aiden alan albert alec alejandro alex alexa
alexander alexandra alexis alice alicia alison allison allyson alvin
amanda amelia amy andrea andrew andy angela angelica anita ann anna anne
annette anthony antonio ariana arianna arthur ashley audrey ava
barbara barry beatrice becky belinda ben benjamin bernard beth bethany
beverly billy blake bobby bonnie brad bradley brandon brenda brennan brent
brett brian brianna bridget brittany brock brooke bruce bryan bryce
caleb calvin cameron camila carl carla carlos carmen carole caroline
carolyn carrie casey cassandra cassidy catherine cathy cecilia cedric celeste
chad charles charlie charlotte cheryl chloe chris christian christina christine
christopher cindy claire clara clarence claudia clyde cody colby
colin collin connie connor corey cory courtney craig cristina curtis cynthia
danny daniel danielle darren darryl dave david deanna debbie deborah debra
denise dennis derek derrick devin devon diana diane diego dominic donald
donna doris dorothy doug douglas duncan dustin dylan
eddie edgar edith edmund edward edwin eileen elaine eleanor elena eli elijah
elisabeth eliza elizabeth ella ellen elliot elliott ellis eloise elsa emily
emma eric erica erik erika erin ernest esmeralda ethan eugene eva evan
evelyn everett ezekiel ezra
fabian felicia felix fernando fiona francis francisco fred frederick
gabriel gabriela gabrielle gail garrett gary gavin george georgina gerald
geraldine gerard gillian gina giovanni glenda glenn gloria gordon graham
greg gregory greta gretchen guido gustavo gwen gwendolyn
hailey haley hannah harold harriet harrison harry harvey hayden hayley
heather hector helen helena henry herbert herman hillary holly howard hugh
hugo
ian ida igor ilene irene irma isaac isabel isabella isabelle isaiah ivan
ivana
jace jacob jacqueline jacques jada jaime jake jamal james jamie janice
jared jarod jarrett jason javier jay jayden jean jeanette jeanne jeff
jeffrey jen jenna jennifer jenny jeremiah jeremy jermaine jerome jerry
jesse jessica jessie jesus jill jillian jim jimmy joan joann joanna joanne
jocelyn jodie jody joe joel joey johanna john johnny jon jonah jonas
jonathan jonathon jorge jose joseph josephine josh joshua josiah joyce
juan juanita judith judy julia julian juliana julie juliet juliette julio
julius justin
kaitlin kaitlyn kara karen kari karina karl karla kate katelyn katherine
kathleen kathryn kathy katie katrina kayla kaylee keith kelly kelsey ken
kendall kendra kenneth kenny kent kerry kevin khloe kim kimberly kirk
kirsten krista kristen kristin kristina kristine kristopher kurt kyle
kylie
lacey laura lauren lawrence leah leland lenny leo leon leonard leslie
lester levi liam lillian linda lindsay lindsey lisa lloyd logan lois lola
lonnie lorena lorenzo lori lorraine louis louise lucas lucia lucille lucy
luis luke luther lydia lyle lynn
mackenzie madeline madelyn madison maeve maggie malcolm mallory mandy
manuel marc marcel marcia marco marcos marcus margaret marguerite maria
mariah mariana marie marilyn marina mario marion marisa marissa marlene
marlon martha martin marty marvin mary maryam matilda matt matthew
maureen maurice maxine maya meagan megan meghan melanie melinda
melissa melvin meredith mia micah michael micheal michelle mick mickey
miguel mike mikayla mila mildred milton mindy miranda miriam mitchell
molly mona monica monique morgan morris morton murray mya myra myron
nadia nadine nancy naomi natalie natasha nate nathan nathaniel neil
nelson nicholas nichole nick nicki nicole nina noah noel noelle nolan
nora norma norman
oliver olivia omar orlando oscar oswald otis owen
pablo paige pam pamela paolo patricia patrick paul paula pauline pedro
peggy penelope perry pete peter peyton phil philip phillip phoebe phyllis
pierre preston priscilla
quentin quinn
rachel rachelle rae rafael ralph ramon ramona randall randolph randy
raquel raul raymond rebecca regina reginald reid renee reuben rex rhonda
ricardo richard rick rickey ricky riley rita robert roberta roberto
rochelle rodney roger roland ron ronald ronda ronnie rory rosie ross
rowan roxanne royce ruben rudolph rudy rupert russell ruth ryan
sabrina sadie sally salvador sam samantha samuel sandra sara sarah
saul sawyer schuyler scott sean sebastian selena serena seth
shane shannon shari sharon shaun shawn shawna shayla sheila shelby
sheldon shelley sheri sherri sherry sheryl shirley sidney simon
simone sofia sonia sonya sophia sophie spencer stacey staci stacy stan
stanley stefan stefanie stephan stephanie stephen steve steven
stewart stuart sue susan susanna susanne suzanne sydney sylvia
tabitha tamara tammy tanya tara tatiana teresa teri terra terrence terri
terry tessa theodore theresa thomas tiffany tim timmy timothy tina tobias
toby todd tom tommy toni tony tonya tracey traci tracy travis trent
trenton trevor trey tricia trisha tristan tucker tyler tyrone tyson
ulysses ursula
valerie valerie vanessa vaughn vera vernon veronica vicente vicki vickie
vicky victor victoria vincent vinnie virginia vivian
wallace walter wanda warren wayne wendi wendy wesley whitney wilbur
wiley wilfred willa william willie willis wilma wilson winston wyatt
xavier ximena
yasmine yesenia yolanda yvette yvonne
zach zachary zack zane zoe zoey
`

var handleSuffixes = []string{
	"official", "designs", "gaming", "plays", "live", "ttv", "irl", "bot", "art", "tv", "hq", "yt",
}

var commonFirstNames map[string]bool

func init() {
	commonFirstNames = make(map[string]bool, 600)
	for n := range strings.FieldsSeq(commonFirstNamesRaw) {
		commonFirstNames[n] = true
	}
}

func isCommonDictionaryWord(w string) bool {
	check := func(s string) bool {
		if _, ok := commonWordWeights[s]; ok {
			return true
		}
		return standardStopwords[s] || strictExtraStopwords[s]
	}
	if check(w) {
		return true
	}
	if strings.HasSuffix(w, "s") && len(w) > 3 && check(strings.TrimSuffix(w, "s")) {
		return true
	}
	if strings.HasSuffix(w, "es") && len(w) > 4 && check(strings.TrimSuffix(w, "es")) {
		return true
	}
	return false
}

func splitHandleSegments(raw string) []string {
	var parts []string
	var cur []rune
	runes := []rune(raw)

	flush := func() {
		if len(cur) > 0 {
			parts = append(parts, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}

	for i, r := range runes {
		if !unicode.IsLetter(r) {
			flush()
			continue
		}
		if len(cur) > 0 && unicode.IsUpper(r) {
			prev := cur[len(cur)-1]
			nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextIsLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return parts
}

func extractHandleNameTokens(rawName string) []string {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rawName), "@"))
	if trimmed == "" {
		return nil
	}
	full := strings.ToLower(trimmed)
	seen := make(map[string]struct{}, 6)
	var out []string
	add := func(tok string) {
		tok = normalizeToken(normalizeApostrophes(tok))
		if len(tok) < 2 {
			return
		}
		if _, ok := seen[tok]; ok {
			return
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}

	add(full)

	for _, seg := range splitHandleSegments(trimmed) {
		if len(seg) < 3 || slices.Contains(handleSuffixes, seg) {
			continue
		}
		if commonFirstNames[seg] || (!isCommonDictionaryWord(seg) && len(seg) >= 4) {
			add(seg)
		}
	}

	for _, suf := range handleSuffixes {
		if strings.HasSuffix(full, suf) && len(full) > len(suf)+3 {
			stem := strings.TrimRight(strings.TrimSuffix(full, suf), "_-0123456789")
			if len(stem) >= 4 && !isCommonDictionaryWord(stem) {
				add(stem)
			}
		}
	}

	slices.Sort(out)
	return out
}

func recordSeenUser(dst map[string]struct{}, userName, displayName string) {
	if dst == nil {
		return
	}
	if u := strings.TrimSpace(userName); u != "" {
		dst[u] = struct{}{}
	}
	if d := strings.TrimSpace(displayName); d != "" {
		dst[d] = struct{}{}
	}
}

func buildIgnoredNameSet(seen map[string]struct{}, opts filterOptions, tcCfg tcFilterLists) map[string]bool {
	if !opts.IgnoreNames {
		return nil
	}
	out := make(map[string]bool, len(seen)*2+len(defaultBots)+len(tcCfg.CustomBots)+len(tcCfg.BroadcasterAccounts))
	addHandle := func(name string) {
		for _, tok := range extractHandleNameTokens(name) {
			out[tok] = true
		}
	}
	for name := range seen {
		addHandle(name)
	}
	for name := range defaultBots {
		addHandle(name)
	}
	for name := range tcCfg.CustomBots {
		addHandle(name)
	}
	for name := range tcCfg.BroadcasterAccounts {
		addHandle(name)
	}
	for name := range parseCSVSet(opts.IgnoredUsers) {
		addHandle(name)
	}
	return out
}

func isFilteredName(wl string, ignoredNames map[string]bool) bool {
	return commonFirstNames[wl] || ignoredNames[wl]
}
