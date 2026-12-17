// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// Matching a message to notes is plain code, no model call. Words are folded
// (case, accents, ß). A note's triggers are words or short phrases. A
// trigger word matches a word of the message when they're equal, when one is
// the other with a common ending ("deck", "decks"; "Rechnung", "Rechnungen";
// "migrate", "migration"), or when a word of 6 letters or more is inside the
// other (German compounds: "Quartalspräsentation"). A phrase matches its
// words in a row. So "use case" doesn't come up for "use", nor "work" for
// "workspace".
//
// A trigger the user writes in more than 1 in 10 of their messages ("agent",
// in a product about agents) counts half: a note comes up when a message
// matches one of its other triggers, or two common ones. Search, which the
// agent asks for, matches more loosely (wordsMatch).

var accents = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a", 'æ': "ae",
	'ç': "c", 'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i", 'ñ': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o", 'œ': "oe",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u", 'ý': "y", 'ÿ': "y", 'ß': "ss",
}

// fold lowers a text and takes the accents off its letters.
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if a, ok := accents[r]; ok {
			b.WriteString(a)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// minWord is the shortest word that counts; minContained the shortest that
// counts inside another.
const (
	minWord      = 3
	minContained = 4
)

// words returns a text's folded words of minWord letters or more, once each.
func words(s string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, w := range strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= minWord && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// wordsMatch reports whether two folded words match.
func wordsMatch(a, b string) bool {
	if a == b {
		return true
	}
	short, long := a, b
	if len([]rune(short)) > len([]rune(long)) {
		short, long = long, short
	}
	return len([]rune(short)) >= minContained && strings.Contains(long, short)
}

// hits counts the words of want that match a word of in.
func hits(want, in []string) int {
	n := 0
	for _, w := range want {
		for _, x := range in {
			if wordsMatch(w, x) {
				n++
				break
			}
		}
	}
	return n
}

// endings a trigger word may have in a message, or the message's word.
var endings = map[string]bool{"s": true, "es": true, "e": true, "en": true, "er": true, "n": true, "d": true, "ed": true, "ing": true, "nen": true}

// termMatch reports whether a trigger word and a message word, folded, match.
func termMatch(t, w string) bool {
	if t == w {
		return true
	}
	short, long := []rune(t), []rune(w)
	if len(short) > len(long) {
		short, long = long, short
	}
	ss, ls := string(short), string(long)
	switch {
	case len(short) >= minWord && strings.HasPrefix(ls, ss) && endings[string(long[len(short):])]:
		return true
	// policy, policies
	case len(short) >= 4 && short[len(short)-1] == 'y' && ls == string(short[:len(short)-1])+"ies":
		return true
	// migrate, migration; decide, deciding
	case len(short) >= 5 && short[len(short)-1] == 'e' && strings.HasPrefix(ls, string(short[:len(short)-1])):
		rest := string(long[len(short)-1:])
		return rest == "ion" || rest == "ions" || rest == "ing"
	}
	return len(short) >= 6 && strings.Contains(ls, ss)
}

// tokens returns a text's folded words, in order, short ones too, for
// matching phrases.
func tokens(s string) []string {
	return strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// phraseIn reports whether a trigger's words come in a row in a message's.
func phraseIn(phrase, msg []string) bool {
	for i := 0; i+len(phrase) <= len(msg); i++ {
		ok := true
		for j, t := range phrase {
			if !termMatch(t, msg[i+j]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// triggerTerms reads a note's triggers: each a word or a phrase, as its
// folded words.
func triggerTerms(s string) [][]string {
	out := [][]string{}
	for _, p := range strings.Split(s, ",") {
		if t := tokens(p); len(t) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// score is how well a message matches a note's triggers: 2 for each
// trigger that matches, 1 for a common one. A note comes up at 2.
func score(terms [][]string, msg []string, common func([]string) bool) int {
	n := 0
	for _, t := range terms {
		if phraseIn(t, msg) {
			if common != nil && common(t) {
				n++
			} else {
				n += 2
			}
		}
	}
	return n
}

// stopWords aren't triggers on their own.
var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`about after also always because been before being could does done each
		from have into just like make more most much must need only other over prefer prefers rather
		really should some such than that their them then there these they this those very want wants
		what when where which while will with would your yours
		all and any are but can did for get got has how its may new not now one our out own see the
		too use was way who why yes you
		aber alle auch bitte dann dass diese dieser einem einen einer haben immer kann keine mehr
		nach nicht noch oder schon sein sind soll uber unsere viel vom wenn werden wird zum zur
		auf aus bei das dem den der des die ein fur hat ich ist mit uns und von was wie wir`) {
		stopWords[w] = true
	}
}

// maxTriggers bounds a note's triggers.
const maxTriggers = 5

// triggersFrom makes a note's triggers: the words and phrases given,
// comma-separated, else the text's words of 4 letters or more; never a stop
// word on its own, nor a word of one letter.
func triggersFrom(given, text string) string {
	out := []string{}
	if strings.TrimSpace(given) == "" {
		for _, w := range words(text) {
			if stopWords[w] || len([]rune(w)) < minContained {
				continue
			}
			out = append(out, w)
			if len(out) == maxTriggers {
				break
			}
		}
		return strings.Join(out, ", ")
	}
	seen := map[string]bool{}
	for _, p := range strings.Split(given, ",") {
		t := tokens(p)
		key := strings.Join(t, " ")
		if len(t) == 0 || seen[key] || (len(t) == 1 && (stopWords[t[0]] || len([]rune(t[0])) < 2)) {
			continue
		}
		seen[key] = true
		out = append(out, strings.ToLower(strings.Join(strings.Fields(p), " ")))
		if len(out) == maxTriggers {
			break
		}
	}
	return strings.Join(out, ", ")
}

// Common triggers: those in more than commonShare of the owner's messages
// of the last 30 days, counted again every few hours. With fewer than
// commonMin messages, none is.
const (
	commonShare = 0.10
	commonMin   = 30
	commonEvery = 6 * time.Hour
	commonLimit = 2000
)

var common struct {
	sync.Mutex
	at   time.Time
	msgs [][]string
	memo map[string]bool
}

// isCommon reports whether the owner writes a trigger often.
func isCommon(term []string) bool {
	common.Lock()
	defer common.Unlock()
	if common.memo == nil || now().Sub(common.at) > commonEvery {
		common.at, common.memo, common.msgs = now(), map[string]bool{}, nil
		for _, m := range db.OwnerMessagesSince(now().Add(-30*24*time.Hour), commonLimit) {
			text, _ := withoutAttachments(m)
			common.msgs = append(common.msgs, tokens(text))
		}
	}
	if len(common.msgs) < commonMin {
		return false
	}
	key := strings.Join(term, " ")
	if v, ok := common.memo[key]; ok {
		return v
	}
	n := 0
	for _, m := range common.msgs {
		if phraseIn(term, m) {
			n++
		}
	}
	v := float64(n) > commonShare*float64(len(common.msgs))
	common.memo[key] = v
	return v
}

// forgetCommon makes the next match count again.
func forgetCommon() {
	common.Lock()
	common.memo = nil
	common.Unlock()
}
