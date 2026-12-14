package store

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Hit is a search result.
type Hit struct {
	Summary
	Fuzzy bool    `json:"fuzzy,omitempty"` // found by similarity, not by the exact text
	Score float64 `json:"-"`
}

// fold lowercases and strips accents (ä → a) for fuzzy matching.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func terms(q string) []string {
	return strings.FieldsFunc(q, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;", r)
	})
}

func ftsPhrase(t string) string { return `"` + strings.ReplaceAll(t, `"`, `""`) + `"` }

// Search finds entries by text: exact code first, then FTS (trigram: substrings of 3+ characters, so "kabel" finds
// "Ladekabel"), then – if that finds little – similar spellings ("adaptr" finds "Adapter").
// kind filters (empty = all).
func (s *Store) Search(q string, kind string, limit int) ([]Hit, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return []Hit{}, nil
	}
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	var hits []Hit
	add := func(id int64, score float64, fuzzy bool) error {
		if seen[id] {
			return nil
		}
		x, err := scanSummary(s.db.QueryRow(`SELECT `+summaryCols+` FROM entries e WHERE e.id = ?`, id))
		if err != nil {
			return err
		}
		if kind != "" && x.Kind != kind {
			return nil
		}
		seen[id] = true
		x.Path = t.path(id)
		hits = append(hits, Hit{Summary: x, Fuzzy: fuzzy, Score: score})
		return nil
	}

	// 1. exact code or alias
	if id, err := codeOwner(s.db, NormalizeCode(q)); err != nil {
		return nil, err
	} else if id != 0 {
		if err := add(id, 1e9, false); err != nil {
			return nil, err
		}
	}

	// 2. full text: every term of 3+ characters must appear; shorter terms filter afterwards
	var long, short []string
	for _, tm := range terms(q) {
		if utf8.RuneCountInString(tm) >= 3 {
			long = append(long, ftsPhrase(tm))
		} else {
			short = append(short, fold(tm))
		}
	}
	if len(long) > 0 {
		rows, err := s.db.Query(`SELECT rowid, bm25(entries_fts, 10.0, 8.0, 4.0, 6.0, 2.0, 1.0, 3.0) FROM entries_fts
			WHERE entries_fts MATCH ? ORDER BY 2 LIMIT ?`, strings.Join(long, " AND "), limit*3)
		if err != nil {
			return nil, err
		}
		type r struct {
			id    int64
			score float64
		}
		var found []r
		for rows.Next() {
			var x r
			if err := rows.Scan(&x.id, &x.score); err != nil {
				rows.Close()
				return nil, err
			}
			found = append(found, x)
		}
		rows.Close()
		for _, x := range found {
			if len(short) > 0 && !s.containsAll(x.id, short) {
				continue
			}
			if err := add(x.id, -x.score, false); err != nil {
				return nil, err
			}
		}
	} else if len(short) > 0 {
		// only short terms ("K3", "12"): plain substring match on name and codes
		rows, err := s.db.Query(`SELECT id FROM entries`)
		if err != nil {
			return nil, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			if s.containsAll(id, short) {
				if err := add(id, 1, false); err != nil {
					return nil, err
				}
			}
		}
	}

	// 3. similar spellings when the text search found little
	if len(hits) < 5 {
		fz, err := s.fuzzy(q, limit)
		if err != nil {
			return nil, err
		}
		for _, f := range fz {
			if err := add(f.id, f.score, true); err != nil {
				return nil, err
			}
		}
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	if hits == nil {
		hits = []Hit{}
	}
	return hits, nil
}

// containsAll checks that every (folded) term occurs in the entry's name, codes, category or tags.
func (s *Store) containsAll(id int64, ts []string) bool {
	var name, code, cat, tags string
	if err := s.db.QueryRow(`SELECT name, COALESCE(code, ''), category, tags FROM entries WHERE id = ?`, id).Scan(&name, &code, &cat, &tags); err != nil {
		return false
	}
	al, _ := s.Aliases(id)
	text := name + " " + code + " " + cat + " " + tags
	for _, a := range al {
		text += " " + a.Code
	}
	text = fold(text)
	for _, t := range ts {
		if !strings.Contains(text, t) {
			return false
		}
	}
	return true
}

type scored struct {
	id    int64
	score float64
}

func trigrams(w string) map[string]bool {
	r := []rune(" " + w + " ")
	out := map[string]bool{}
	for i := 0; i+3 <= len(r); i++ {
		out[string(r[i:i+3])] = true
	}
	return out
}

// similarity of a query word to the best-matching word of a text, 0–1: trigram overlap (Dice) or edit distance,
// whichever is better; parts of compound words count ("kabl" ≈ "kabel" inside "ladekabel").
func similarity(qw string, words []string) float64 {
	qt := trigrams(qw)
	qr := []rune(qw)
	best := 0.0
	for _, w := range words {
		wt := trigrams(w)
		common := 0
		for g := range qt {
			if wt[g] {
				common++
			}
		}
		if d := 2 * float64(common) / float64(len(qt)+len(wt)); d > best {
			best = d
		}
		wr := []rune(w)
		if len(wr) > len(qr) && strings.Contains(w, qw) && best < 0.9 {
			best = 0.9
		}
		if len(qr) < 4 { // edit distance is too loose for very short words
			continue
		}
		// edit distance against the word and against its pieces of about the query's length
		cands := [][]rune{wr}
		if len(wr) > len(qr)+1 {
			for n := len(qr) - 1; n <= len(qr)+1; n++ {
				for i := 0; i+n <= len(wr); i++ {
					cands = append(cands, wr[i:i+n])
				}
			}
		}
		for _, c := range cands {
			d := levenshtein(qr, c)
			m := len(qr)
			if len(c) > m {
				m = len(c)
			}
			sim := 1 - float64(d)/float64(m)
			if len(c) < len(wr) {
				sim *= 0.95 // a piece of a word is a little less convincing than the whole word
			}
			if sim > best {
				best = sim
			}
		}
	}
	return best
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// fuzzy scores every entry's name, category and tags against the query words.
func (s *Store) fuzzy(q string, limit int) ([]scored, error) {
	qws := terms(fold(q))
	if len(qws) == 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT id, name, category, tags, COALESCE(code, '') FROM entries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []scored
	for rows.Next() {
		var id int64
		var name, cat, tagsJSON, code string
		if err := rows.Scan(&id, &name, &cat, &tagsJSON, &code); err != nil {
			return nil, err
		}
		var tags []string
		_ = json.Unmarshal([]byte(tagsJSON), &tags)
		words := terms(fold(name + " " + cat + " " + strings.Join(tags, " ") + " " + code))
		total := 0.0
		ok := true
		for _, qw := range qws {
			sim := similarity(qw, words)
			if sim < 0.75 {
				ok = false
				break
			}
			total += sim
		}
		if ok {
			out = append(out, scored{id, total / float64(len(qws))})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].score > out[j].score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, rows.Err()
}

// Suggestion is a place where something new could go.
type Suggestion struct {
	Location
	Similar []string `json:"similar"` // names of similar things already there
	Score   float64  `json:"score"`
}

// Suggest proposes locations for a new thing: the places that already hold similar things (same words in the name,
// same category, shared tags), best first. Claude (or the user) makes the final call with the descriptions.
func (s *Store) Suggest(name, category string, tags []string, limit int) ([]Suggestion, error) {
	if limit <= 0 || limit > 30 {
		limit = 8
	}
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	bag, err := bagID(s.db)
	if err != nil {
		return nil, err
	}
	score := map[int64]float64{}
	similar := map[int64][]string{}
	consider := func(itemID int64, w float64) {
		n, ok := t[itemID]
		if !ok || !n.parent.Valid {
			return
		}
		loc := n.parent.Int64
		if bag != 0 && (loc == bag || t.under(loc, bag)) {
			return // the bag is no place to store things
		}
		score[loc] += w
		if len(similar[loc]) < 5 && !contains(similar[loc], n.part.Name) {
			similar[loc] = append(similar[loc], n.part.Name)
		}
	}
	// where other items of the same type are is the strongest hint
	if tid, err := typeIDByName(s.db, name); err == nil && tid != 0 {
		ids, err := s.ids(`SELECT id FROM entries WHERE type_id = ?`, tid)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			consider(id, 3)
		}
	}
	if strings.TrimSpace(name) != "" {
		for _, word := range terms(name) {
			if utf8.RuneCountInString(word) < 3 {
				continue
			}
			hits, err := s.Search(word, KindItem, 40)
			if err != nil {
				return nil, err
			}
			for _, h := range hits {
				w := 1.0
				if h.Fuzzy {
					w = 0.5
				}
				consider(h.ID, w)
			}
		}
	}
	if c := strings.TrimSpace(category); c != "" {
		ids, err := s.ids(`SELECT id FROM entries WHERE kind = 'item' AND lower(category) = lower(?)`, c)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			consider(id, 1.5)
		}
	}
	for _, tag := range CleanTags(tags) {
		ids, err := s.ids(`SELECT e.id FROM entries e, json_each(e.tags) j WHERE e.kind = 'item' AND lower(j.value) = lower(?)`, tag)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			consider(id, 1)
		}
	}
	locs, err := s.Locations(0)
	if err != nil {
		return nil, err
	}
	byID := map[int64]Location{}
	for _, l := range locs {
		byID[l.ID] = l
	}
	out := []Suggestion{}
	for id, sc := range score {
		l, ok := byID[id]
		if !ok { // not a location (should not happen with the nesting rules) – still show it
			x, err := scanSummary(s.db.QueryRow(`SELECT `+summaryCols+` FROM entries e WHERE e.id = ?`, id))
			if err != nil {
				continue
			}
			x.Path = t.path(id)
			l = Location{Summary: x}
		}
		out = append(out, Suggestion{Location: l, Similar: similar[id], Score: sc})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func (s *Store) ids(q string, args ...any) ([]int64, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Export is a complete JSON backup of the inventory (photos as file names).
type Export struct {
	Version  int                `json:"version"`
	Types    []Type             `json:"types"`
	Projects []Project          `json:"projects"`
	Uses     []Use              `json:"uses"`
	Entries  []Entry            `json:"entries"`
	Aliases  map[string][]Alias `json:"aliases"`
	Photos   map[string][]Photo `json:"photos"`
	History  []Event            `json:"history"`
}

// ExportAll returns everything.
func (s *Store) ExportAll() (Export, error) {
	ex := Export{Version: 3, Aliases: map[string][]Alias{}, Photos: map[string][]Photo{}}
	var err error
	if ex.Projects, err = s.Projects(true); err != nil {
		return ex, err
	}
	if ex.Uses, err = queryUses(s.db, ``); err != nil {
		return ex, err
	}
	tids, err := s.ids(`SELECT id FROM types ORDER BY id`)
	if err != nil {
		return ex, err
	}
	for _, id := range tids {
		t, err := getType(s.db, id)
		if err != nil {
			return ex, err
		}
		ex.Types = append(ex.Types, t)
	}
	rows, err := s.db.Query(`SELECT ` + entryCols + ` FROM entries ORDER BY id`)
	if err != nil {
		return ex, err
	}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			rows.Close()
			return ex, err
		}
		ex.Entries = append(ex.Entries, e)
	}
	rows.Close()
	for i, e := range ex.Entries {
		key := fmt.Sprint(e.ID)
		if a, err := s.Aliases(e.ID); err == nil && len(a) > 0 {
			ex.Aliases[key] = a
		}
		if p, err := s.Photos(e.ID); err == nil && len(p) > 0 {
			ex.Photos[key] = p
		}
		if p, err := s.Ports(e.ID); err == nil && len(p) > 0 {
			ex.Entries[i].Ports = p
		}
	}
	rows2, err := s.db.Query(`SELECT id, entry_id, entry_name, at, action, detail, actor FROM history ORDER BY id`)
	if err != nil {
		return ex, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var ev Event
		if err := rows2.Scan(&ev.ID, &ev.EntryID, &ev.EntryName, &ev.At, &ev.Action, &ev.Detail, &ev.Actor); err != nil {
			return ex, err
		}
		ex.History = append(ex.History, ev)
	}
	return ex, rows2.Err()
}
