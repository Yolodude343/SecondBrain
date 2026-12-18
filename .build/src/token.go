package main

import (
	_ "embed"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The vocabulary comes from OpenAI's o200k_base encoding. It is embedded, so
// the exe needs no network and no data file beside it.
//
//go:embed data/o200k_base.tiktoken
var vocabData []byte

type tokenizer struct {
	// Two folder stores can count at the same time. The cache is shared, so
	// one lock protects it; a map write under another read would crash the app.
	mu    sync.Mutex
	ranks map[string]int
	cache map[string]int
}

var (
	tokOnce sync.Once
	tokInst *tokenizer
	tokErr  error
)

func loadTokenizer() (*tokenizer, error) {
	tokOnce.Do(func() {
		t := &tokenizer{ranks: make(map[string]int, 200000), cache: make(map[string]int, 4096)}
		s := vocabData
		for len(s) > 0 {
			var line []byte
			if i := indexByte(s, '\n'); i >= 0 {
				line, s = s[:i], s[i+1:]
			} else {
				line, s = s, nil
			}
			line = trimSpaceBytes(line)
			if len(line) == 0 {
				continue
			}
			sp := indexByte(line, ' ')
			if sp <= 0 {
				continue
			}
			raw, err := base64.StdEncoding.DecodeString(string(line[:sp]))
			if err != nil || len(raw) == 0 {
				continue
			}
			n, err := strconv.Atoi(string(trimSpaceBytes(line[sp+1:])))
			if err != nil {
				continue
			}
			t.ranks[string(raw)] = n
		}
		if len(t.ranks) < 1000 {
			tokErr = errors.New("the token list is empty")
			return
		}
		tokInst = t
	})
	return tokInst, tokErr
}

func indexByte(b []byte, c byte) int {
	for i := range b {
		if b[i] == c {
			return i
		}
	}
	return -1
}

func trimSpaceBytes(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\r' || b[0] == '\t') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\r' || b[len(b)-1] == '\t') {
		b = b[:len(b)-1]
	}
	return b
}

// Count returns the number of tokens in s.
func (t *tokenizer) Count(s string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, p := range splitPieces(s) {
		if v, ok := t.cache[p]; ok {
			n += v
			continue
		}
		k := len(t.encodePiece(p))
		if len(t.cache) < 200000 {
			t.cache[p] = k
		}
		n += k
	}
	return n
}

// encodePiece applies the byte-pair merges to one piece of text.
func (t *tokenizer) encodePiece(p string) [][]byte {
	if p == "" {
		return nil
	}
	if _, ok := t.ranks[p]; ok {
		return [][]byte{[]byte(p)}
	}
	parts := make([][]byte, len(p))
	for i := 0; i < len(p); i++ {
		parts[i] = []byte{p[i]}
	}
	for {
		best, bestRank := -1, 1<<62
		for i := 0; i+1 < len(parts); i++ {
			if len(parts[i])+len(parts[i+1]) > len(p) {
				continue
			}
			m := string(parts[i]) + string(parts[i+1])
			if r, ok := t.ranks[m]; ok && r < bestRank {
				bestRank, best = r, i
			}
		}
		if best < 0 {
			break
		}
		merged := make([]byte, 0, len(parts[best])+len(parts[best+1]))
		merged = append(merged, parts[best]...)
		merged = append(merged, parts[best+1]...)
		parts[best] = merged
		parts = append(parts[:best+1], parts[best+2:]...)
	}
	return parts
}

// splitPieces cuts text the way the o200k encoding does before the merges:
// a word with at most one leading mark, a run of up to three digits, a run of
// punctuation, a run of whitespace, and a contraction.
func splitPieces(s string) []string {
	out := make([]string, 0, len(s)/3+8)
	i := 0
	for i < len(s) {
		if end, ok := wordEnd(s, i); ok {
			out = append(out, s[i:end])
			i = end
			continue
		}
		if r, ok := runeAt(s, i); ok && unicode.IsDigit(r) {
			j := i
			for k := 0; k < 3; k++ {
				r2, ok := runeAt(s, j)
				if !ok || !unicode.IsDigit(r2) {
					break
				}
				_, w := utf8.DecodeRuneInString(s[j:])
				j += w
			}
			out = append(out, s[i:j])
			i = j
			continue
		}
		if end, ok := punctEnd(s, i); ok {
			out = append(out, s[i:end])
			i = end
			continue
		}
		if r, ok := runeAt(s, i); ok && unicode.IsSpace(r) {
			j := i
			lastNL := -1
			for j < len(s) {
				r2, w2 := utf8.DecodeRuneInString(s[j:])
				if !unicode.IsSpace(r2) {
					break
				}
				if r2 == '\n' || r2 == '\r' {
					lastNL = j
				}
				j += w2
			}
			if lastNL >= 0 {
				out = append(out, s[i:lastNL+1])
				i = lastNL + 1
				continue
			}
			out = append(out, s[i:j])
			i = j
			continue
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		if w == 0 {
			w = 1
		}
		out = append(out, s[i:i+w])
		i += w
	}
	return out
}

func runeAt(s string, i int) (rune, bool) {
	if i >= len(s) {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r, true
}

func isUpperLetter(r rune) bool { return unicode.IsUpper(r) || unicode.IsTitle(r) }

func isLowerLetter(r rune) bool {
	if unicode.IsLower(r) {
		return true
	}
	return unicode.IsLetter(r) && !unicode.IsUpper(r) && !unicode.IsTitle(r)
}

// wordEnd matches: one optional mark, then a letter run split at a capital
// letter, then an optional English contraction.
func wordEnd(s string, i int) (int, bool) {
	j := i
	if r, ok := runeAt(s, j); ok && !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\r' && r != '\n' {
		_, w := utf8.DecodeRuneInString(s[j:])
		j += w
	}
	r, ok := runeAt(s, j)
	if !ok || !unicode.IsLetter(r) {
		return 0, false
	}
	end := letterEnd(s, j)
	if end == j {
		return 0, false
	}
	if k, ok := contractionEnd(s, end); ok {
		end = k
	}
	return end, true
}

func letterEnd(s string, i int) int {
	j := i
	for j < len(s) {
		r, w := utf8.DecodeRuneInString(s[j:])
		if !isUpperLetter(r) {
			break
		}
		j += w
	}
	k := j
	for k < len(s) {
		r, w := utf8.DecodeRuneInString(s[k:])
		if !isLowerLetter(r) {
			break
		}
		k += w
	}
	if k > j {
		return k
	}
	if j > i {
		return j
	}
	k = i
	for k < len(s) {
		r, w := utf8.DecodeRuneInString(s[k:])
		if !isLowerLetter(r) {
			break
		}
		k += w
	}
	return k
}

func contractionEnd(s string, i int) (int, bool) {
	if i >= len(s) || s[i] != '\'' {
		return i, false
	}
	rest := s[i:]
	if len(rest) > 4 {
		rest = rest[:4]
	}
	low := strings.ToLower(rest)
	for _, c := range []string{"'s", "'t", "'re", "'ve", "'ll", "'m", "'d"} {
		if strings.HasPrefix(low, c) {
			return i + len(c), true
		}
	}
	return i, false
}

func punctEnd(s string, i int) (int, bool) {
	j := i
	if j < len(s) && s[j] == ' ' {
		j++
	}
	k := j
	for k < len(s) {
		r, w := utf8.DecodeRuneInString(s[k:])
		if unicode.IsSpace(r) || unicode.IsLetter(r) || unicode.IsDigit(r) {
			break
		}
		k += w
	}
	if k == j {
		return 0, false
	}
	for k < len(s) && (s[k] == '\r' || s[k] == '\n') {
		k++
	}
	return k, true
}
