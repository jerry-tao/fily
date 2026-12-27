package scraper

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// MatchDecision classifies an automated candidate evaluation.
type MatchDecision string

const (
	MatchMatched   MatchDecision = "matched"
	MatchAmbiguous MatchDecision = "ambiguous"
	MatchUnmatched MatchDecision = "unmatched"
)

const maxReviewCandidates = 8

// MatchOutcome holds the decision and ranked candidates for auto-scraping.
type MatchOutcome struct {
	Decision   MatchDecision
	Best       *Candidate
	Candidates []Candidate
}

type scoredCandidate struct {
	cand  Candidate
	score float64
}

// ScoreVideoCandidates ranks movie/TV candidates against parsed query hints and decides
// whether the top match is high-confidence enough to auto-apply or should be held for user review.
func ScoreVideoCandidates(title, altTitle string, year int, extIDs ExternalIDs, candidates []Candidate) MatchOutcome {
	if len(candidates) == 0 {
		return MatchOutcome{Decision: MatchUnmatched}
	}

	// Deduplicate by providerId + id while preserving order.
	seen := make(map[string]bool, len(candidates))
	scored := make([]scoredCandidate, 0, len(candidates))
	for _, c := range candidates {
		key := c.ProviderID + ":" + c.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		sc := scoreVideoCandidate(title, altTitle, year, extIDs, c)
		scored = append(scored, scoredCandidate{cand: c, score: sc})
	}
	if len(scored) == 0 {
		return MatchOutcome{Decision: MatchUnmatched}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if math.Abs(scored[i].score-scored[j].score) > 0.001 {
			return scored[i].score > scored[j].score
		}
		return scored[i].cand.Score > scored[j].cand.Score
	})

	limit := len(scored)
	if limit > maxReviewCandidates {
		limit = maxReviewCandidates
	}
	ranked := make([]Candidate, 0, limit)
	for i := 0; i < limit; i++ {
		ranked = append(ranked, scored[i].cand)
	}

	top := scored[0].score
	second := 0.0
	if len(scored) > 1 {
		second = scored[1].score
	}

	// Exact external ID match always auto-matches.
	if top >= 0.99 {
		best := ranked[0]
		return MatchOutcome{Decision: MatchMatched, Best: &best, Candidates: ranked}
	}
	// High confidence: strong title+year match and either unique or clearly ahead of #2.
	if top >= 0.88 && (len(scored) == 1 || top-second >= 0.16) {
		best := ranked[0]
		return MatchOutcome{Decision: MatchMatched, Best: &best, Candidates: ranked}
	}
	if top >= 0.42 {
		return MatchOutcome{Decision: MatchAmbiguous, Candidates: ranked}
	}
	return MatchOutcome{Decision: MatchUnmatched}
}

func scoreVideoCandidate(title, altTitle string, year int, extIDs ExternalIDs, c Candidate) float64 {
	// Check exact external ID match first.
	for k, v := range extIDs {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == strings.ToLower(c.ProviderID) && strings.EqualFold(c.ID, v) {
			return 1.0
		}
		if cv := c.ExternalIDs.Get(lk); cv != "" && strings.EqualFold(cv, v) {
			return 1.0
		}
	}

	titleSim := bestTitleSimilarity([]string{title, altTitle}, []string{c.Title, c.OriginalTitle})
	score := titleSim * 0.75

	candYear := 0
	if len(c.Year) >= 4 {
		candYear, _ = strconv.Atoi(c.Year[:4])
	}
	if year > 0 && candYear > 0 {
		diff := year - candYear
		if diff < 0 {
			diff = -diff
		}
		switch {
		case diff == 0:
			score += 0.25
		case diff == 1:
			score += 0.15
		case diff == 2:
			score -= 0.05
		default:
			score -= 0.25
		}
	} else if year == 0 && titleSim >= 0.95 {
		// When no year was present in filename, exact title match gets a modest boost
		// (but if multiple same-title candidates exist, gap check keeps it ambiguous).
		score += 0.15
	}

	if score < 0 {
		return 0
	}
	if score > 0.98 {
		return 0.98
	}
	return score
}

// ScoreMusicCandidates ranks track/album candidates against local tags/filename hints.
func ScoreMusicCandidates(title, artist, album string, candidates []Candidate) MatchOutcome {
	if len(candidates) == 0 {
		return MatchOutcome{Decision: MatchUnmatched}
	}
	seen := make(map[string]bool, len(candidates))
	scored := make([]scoredCandidate, 0, len(candidates))
	for _, c := range candidates {
		key := c.ProviderID + ":" + c.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		sc := scoreMusicCandidate(title, artist, album, c)
		scored = append(scored, scoredCandidate{cand: c, score: sc})
	}
	if len(scored) == 0 {
		return MatchOutcome{Decision: MatchUnmatched}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if math.Abs(scored[i].score-scored[j].score) > 0.001 {
			return scored[i].score > scored[j].score
		}
		return scored[i].cand.Score > scored[j].cand.Score
	})

	limit := len(scored)
	if limit > maxReviewCandidates {
		limit = maxReviewCandidates
	}
	ranked := make([]Candidate, 0, limit)
	for i := 0; i < limit; i++ {
		ranked = append(ranked, scored[i].cand)
	}

	top := scored[0].score
	second := 0.0
	if len(scored) > 1 {
		second = scored[1].score
	}
	if top >= 0.88 && (len(scored) == 1 || top-second >= 0.14) {
		best := ranked[0]
		return MatchOutcome{Decision: MatchMatched, Best: &best, Candidates: ranked}
	}
	if top >= 0.45 {
		return MatchOutcome{Decision: MatchAmbiguous, Candidates: ranked}
	}
	return MatchOutcome{Decision: MatchUnmatched}
}

func scoreMusicCandidate(title, artist, album string, c Candidate) float64 {
	titleSim := bestTitleSimilarity([]string{title}, []string{c.Title, c.OriginalTitle})
	// Candidate subtitle for music is typically "Artist · Album" or "Artist".
	candArtist, candAlbum := splitMusicSubtitle(c.Subtitle)

	artistSim := 0.0
	hasArtist := strings.TrimSpace(artist) != ""
	if hasArtist && candArtist != "" {
		artistSim = titleSimilarity(artist, candArtist)
	}
	albumSim := 0.0
	hasAlbum := strings.TrimSpace(album) != ""
	if hasAlbum && candAlbum != "" {
		albumSim = titleSimilarity(album, candAlbum)
	}

	var score float64
	switch {
	case hasArtist && hasAlbum:
		score = titleSim*0.50 + artistSim*0.35 + albumSim*0.15
	case hasArtist:
		score = titleSim*0.60 + artistSim*0.40
	case hasAlbum:
		score = titleSim*0.70 + albumSim*0.30
	default:
		// Only title known: cap below auto-match threshold if ambiguous, allow exact single hit.
		score = titleSim * 0.88
	}
	if score > 0.98 {
		return 0.98
	}
	return score
}

func splitMusicSubtitle(sub string) (artist, album string) {
	sub = strings.TrimSpace(sub)
	if sub == "" {
		return "", ""
	}
	for _, sep := range []string{" · ", " - ", " — ", " / "} {
		if a, b, ok := strings.Cut(sub, sep); ok {
			return strings.TrimSpace(a), strings.TrimSpace(b)
		}
	}
	return sub, ""
}

func bestTitleSimilarity(queries, targets []string) float64 {
	best := 0.0
	for _, q := range queries {
		if strings.TrimSpace(q) == "" {
			continue
		}
		for _, t := range targets {
			if strings.TrimSpace(t) == "" {
				continue
			}
			if sim := titleSimilarity(q, t); sim > best {
				best = sim
			}
		}
	}
	return best
}

func titleSimilarity(a, b string) float64 {
	na := normalizeMatchKey(a)
	nb := normalizeMatchKey(b)
	if na == "" || nb == "" {
		return 0
	}
	if na == nb {
		return 1.0
	}
	if strings.Contains(na, nb) || strings.Contains(nb, na) {
		shorter := float64(min(len([]rune(na)), len([]rune(nb))))
		longer := float64(max(len([]rune(na)), len([]rune(nb))))
		if longer > 0 {
			return 0.55 + 0.30*(shorter/longer)
		}
	}
	// Token Jaccard similarity for multi-word titles.
	ta := matchTokens(a)
	tb := matchTokens(b)
	if len(ta) > 0 && len(tb) > 0 {
		inter := 0
		for k := range ta {
			if tb[k] {
				inter++
			}
		}
		union := len(ta) + len(tb) - inter
		if union > 0 {
			return float64(inter) / float64(union) * 0.85
		}
	}
	return 0
}

func normalizeMatchKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func matchTokens(s string) map[string]bool {
	out := map[string]bool{}
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			out[cur.String()] = true
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}
