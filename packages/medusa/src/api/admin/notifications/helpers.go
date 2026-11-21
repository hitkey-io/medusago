package notifications

import (
	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

// ScopeFeedToActor mirrors scopeFeedToActor: feed notifications are only
// listed for the user they were sent to (or for every user when sent to "").
// Free-text search is only applied when `q` is a top-level filter.
func ScopeFeedToActor(req *medusahttp.MedusaRequest, filters *dal.Record) *dal.Record {
	rest := dal.NewRecord()
	var q any
	hasQ := false
	if filters != nil {
		for _, k := range filters.Keys() {
			v, _ := filters.Get(k)
			if k == "q" {
				q, hasQ = v, true
				continue
			}
			rest.Set(k, v)
		}
	}

	out := dal.NewRecord()
	// ...(q !== undefined ? { q } : {})
	if hasQ && q != nil {
		out.Set("q", q)
	}

	notFeed := dal.NewRecord()
	ne := dal.NewRecord()
	ne.Set("$ne", "feed")
	notFeed.Set("channel", ne)

	toActor := dal.NewRecord()
	var actorID any
	if req.AuthContext != nil {
		actorID, _ = req.AuthContext.Get("actor_id")
	}
	toActor.Set("to", []any{actorID, ""})

	or := dal.NewRecord()
	or.Set("$or", []any{notFeed, toActor})
	out.Set("$and", []any{rest, or})
	return out
}
