package application

import (
	"seanime/internal/modules/episodetags/contracts"
	"seanime/internal/modules/episodetags/domain"
	"strconv"
	"time"
)

func responseFor(e *domain.Entry) contracts.Response {
	if e == nil || e.NotFound {
		ret := unavailable()
		if e != nil {
			ret.MalID = e.MalID
		}
		return ret
	}
	ret := contracts.Response{
		Status:    contracts.StatusReady,
		MalID:     e.MalID,
		Episodes:  make(map[string]domain.Kind, len(e.Episodes)),
		FetchedAt: e.FetchedAt.UTC().Format(time.RFC3339),
		Source:    e.Source,
	}
	for n, k := range e.Episodes {
		ret.Episodes[strconv.Itoa(n)] = k
		if k != domain.KindCanon {
			ret.HasNonCanon = true
		}
	}
	return ret
}

func unavailable() contracts.Response {
	return contracts.Response{Status: contracts.StatusUnavailable, Episodes: map[string]domain.Kind{}}
}

func pending(malID int) contracts.Response {
	return contracts.Response{Status: contracts.StatusPending, MalID: malID, Episodes: map[string]domain.Kind{}}
}
