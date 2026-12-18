package autoselect

// Garceslab Anime: the franchise years of the "same work?" check (identity.go).
//
// Sonarr/TVDB release names carry a franchise's first year ("Spy x Family (2022) - S03E01" for
// Season 3, 2025; "Bleach (2004) - S17E14" for Thousand-Year Blood War, 2024), but an earlier year
// can also be the original of a remake ("Hunter x Hunter (1999)" for the 2011 series,
// "Fullmetal Alchemist (2003)" for Brotherhood, 2009). Both come from anime sources with the same
// episode length, so only AniList's relations tell them apart: the earlier year must be the
// start year of an entry reachable through PREQUEL/PARENT relations.

import (
	"context"
	"errors"
	"fmt"
	"seanime/internal/modules/catalog/contracts/anilist"
	"sync"
	"time"
)

const (
	// franchiseTimeout bounds loading the relations (one AniList request per earlier season; the
	// first hop comes with the media). It only runs when a name has a year before the series'
	// start, and the result is cached.
	franchiseTimeout = 3 * time.Second
	// franchiseMaxHops bounds the requests (Bleach TYBW part 3 → part 2 → part 1 → Bleach is 3).
	franchiseMaxHops  = 12
	franchiseCacheTTL = 24 * time.Hour
)

// franchise is what AniList's relations say about a series' earlier years.
type franchise struct {
	years       map[int]bool   // start years of the entry and of every PREQUEL/PARENT ancestor
	alternative map[int]string // start year → title of an ALTERNATIVE entry (another version)
}

func newFranchise() *franchise {
	return &franchise{years: map[int]bool{}, alternative: map[int]string{}}
}

// isFranchiseYear tells whether y is the start year (±1) of the entry or an earlier season.
func (f *franchise) isFranchiseYear(y int) bool {
	return f.years[y] || f.years[y-1] || f.years[y+1]
}

// alternativeTitle names the other version that started in y (±1), or "".
func (f *franchise) alternativeTitle(y int) string {
	for _, d := range []int{0, -1, 1} {
		if t, ok := f.alternative[y+d]; ok {
			return t
		}
	}
	return ""
}

func (f *franchise) addEdges(rel *anilist.CompleteAnime_Relations) (ancestors []int) {
	if rel == nil {
		return nil
	}
	for _, e := range rel.Edges {
		if e == nil || e.RelationType == nil || e.Node == nil {
			continue
		}
		year := 0
		if sd := e.Node.StartDate; sd != nil && sd.Year != nil {
			year = *sd.Year
		}
		switch *e.RelationType {
		case anilist.MediaRelationPrequel, anilist.MediaRelationParent:
			if year > 0 {
				f.years[year] = true
			}
			ancestors = append(ancestors, e.Node.ID)
		case anilist.MediaRelationAlternative:
			if year > 0 {
				title := fmt.Sprintf("AniList %d", e.Node.ID)
				if e.Node.Title != nil && e.Node.Title.UserPreferred != nil && *e.Node.Title.UserPreferred != "" {
					title = *e.Node.Title.UserPreferred
				} else if e.Node.Title != nil && e.Node.Title.Romaji != nil && *e.Node.Title.Romaji != "" {
					title = *e.Node.Title.Romaji
				}
				if _, ok := f.alternative[year]; !ok {
					f.alternative[year] = fmt.Sprintf("%q (%d)", title, year)
				}
			}
		}
	}
	return ancestors
}

type franchiseEntry struct {
	f  *franchise
	at time.Time
}

// FranchiseCache keeps the relations loaded for each entry for franchiseCacheTTL. One cache is
// shared by every auto-select the releases module builds (it was a package-level variable).
type FranchiseCache struct {
	sync.Mutex
	m map[int]franchiseEntry
}

// NewFranchiseCache returns an empty cache.
func NewFranchiseCache() *FranchiseCache {
	return &FranchiseCache{m: map[int]franchiseEntry{}}
}

// loadFranchise walks the media's PREQUEL/PARENT relations on AniList (the media's own relations
// come with it; each earlier season is one request), within franchiseTimeout. An error means the
// relations aren't known: the caller then accepts earlier years, as before the check.
func (s *AutoSelect) loadFranchise(ctx context.Context, media *anilist.CompleteAnime) (*franchise, error) {
	if media == nil {
		return nil, errors.New("no media")
	}
	s.franchises.Lock()
	if e, ok := s.franchises.m[media.ID]; ok && time.Since(e.at) < franchiseCacheTTL {
		s.franchises.Unlock()
		return e.f, nil
	}
	s.franchises.Unlock()

	if s.platform == nil || s.platform.IsAbsent() || s.platform.Get().GetAnilistClient() == nil {
		return nil, errors.New("no AniList client")
	}
	client := s.platform.Get().GetAnilistClient()
	ctx, cancel := context.WithTimeout(ctx, franchiseTimeout)
	defer cancel()

	fetch := func(id int) (*anilist.CompleteAnime, error) {
		type out struct {
			m   *anilist.CompleteAnime
			err error
		}
		ch := make(chan out, 1)
		go func() {
			defer func() {
				if p := recover(); p != nil {
					ch <- out{err: errors.New("AniList request panicked")}
				}
			}()
			res, err := client.CompleteAnimeByID(ctx, &id)
			if err != nil {
				ch <- out{err: err}
				return
			}
			ch <- out{m: res.GetMedia()}
		}()
		select {
		case o := <-ch:
			if o.err == nil && o.m == nil {
				o.err = fmt.Errorf("AniList entry %d not found", id)
			}
			return o.m, o.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	f := newFranchise()
	if sd := media.GetStartDate(); sd != nil && sd.Year != nil {
		f.years[*sd.Year] = true
	}
	root := media
	if root.Relations == nil {
		m, err := fetch(media.ID)
		if err != nil {
			return nil, err
		}
		root = m
	}
	visited := map[int]bool{media.ID: true}
	queue := f.addEdges(root.Relations)
	for hops := 0; len(queue) > 0; hops++ {
		id := queue[0]
		queue = queue[1:]
		if visited[id] {
			continue
		}
		visited[id] = true
		if hops >= franchiseMaxHops {
			return nil, errors.New("too many earlier seasons")
		}
		m, err := fetch(id)
		if err != nil {
			return nil, err
		}
		if m.ID != id {
			continue // the client answered another entry: nothing to learn from it
		}
		queue = append(queue, f.addEdges(m.Relations)...)
	}

	s.franchises.Lock()
	s.franchises.m[media.ID] = franchiseEntry{f: f, at: time.Now()}
	s.franchises.Unlock()
	return f, nil
}
