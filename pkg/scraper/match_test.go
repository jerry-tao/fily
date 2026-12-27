package scraper

import "testing"

func TestScoreVideoCandidates(t *testing.T) {
	// 1. Exact title + year match with single candidate -> matched
	res := ScoreVideoCandidates("Inception", "", 2010, nil, []Candidate{
		{ProviderID: "tmdb", ID: "27205", Title: "盗梦空间", OriginalTitle: "Inception", Year: "2010"},
	})
	if res.Decision != MatchMatched || res.Best == nil || res.Best.ID != "27205" {
		t.Fatalf("expected matched, got %+v", res)
	}

	// 2. Two identical-title movies with no year -> ambiguous
	res = ScoreVideoCandidates("Dune", "", 0, nil, []Candidate{
		{ProviderID: "tmdb", ID: "438631", Title: "Dune", Year: "2021"},
		{ProviderID: "tmdb", ID: "841", Title: "Dune", Year: "1984"},
	})
	if res.Decision != MatchAmbiguous || len(res.Candidates) != 2 {
		t.Fatalf("expected ambiguous with 2 candidates, got %+v", res)
	}

	// 3. Same two movies, but year 2021 provided -> matched 438631
	res = ScoreVideoCandidates("Dune", "", 2021, nil, []Candidate{
		{ProviderID: "tmdb", ID: "841", Title: "Dune", Year: "1984"},
		{ProviderID: "tmdb", ID: "438631", Title: "Dune", Year: "2021"},
	})
	if res.Decision != MatchMatched || res.Best == nil || res.Best.ID != "438631" {
		t.Fatalf("expected matched 438631, got %+v", res)
	}

	// 4. External ID exact match overrides everything -> matched
	res = ScoreVideoCandidates("Random", "", 0, ExternalIDs{"tmdb": "27205"}, []Candidate{
		{ProviderID: "tmdb", ID: "27205", Title: "盗梦空间", Year: "2010"},
		{ProviderID: "tmdb", ID: "99999", Title: "Random", Year: "2020"},
	})
	if res.Decision != MatchMatched || res.Best == nil || res.Best.ID != "27205" {
		t.Fatalf("expected external ID matched 27205, got %+v", res)
	}
}

func TestScoreMusicCandidates(t *testing.T) {
	// 1. Exact title + artist -> matched
	res := ScoreMusicCandidates("晴天", "周杰伦", "叶惠美", []Candidate{
		{ProviderID: "itunes", ID: "1", Title: "晴天", Subtitle: "周杰伦 · 叶惠美"},
		{ProviderID: "itunes", ID: "2", Title: "晴天 (Live)", Subtitle: "翻唱歌手 · 合集"},
	})
	if res.Decision != MatchMatched || res.Best == nil || res.Best.ID != "1" {
		t.Fatalf("expected music matched 1, got %+v", res)
	}

	// 2. Two identical-title songs with no artist -> ambiguous
	res = ScoreMusicCandidates("Hello", "", "", []Candidate{
		{ProviderID: "itunes", ID: "1", Title: "Hello", Subtitle: "Adele · 25"},
		{ProviderID: "itunes", ID: "2", Title: "Hello", Subtitle: "Lionel Richie · Can't Slow Down"},
	})
	if res.Decision != MatchAmbiguous || len(res.Candidates) != 2 {
		t.Fatalf("expected music ambiguous, got %+v", res)
	}
}
