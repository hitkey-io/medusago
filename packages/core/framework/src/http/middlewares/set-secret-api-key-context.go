package middlewares

import (
	"fmt"

	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/query/src/joiner"
	"github.com/hitkey-io/medusago/packages/core/query/src/query"
	"github.com/hitkey-io/medusago/packages/core/utils/src/caching"
	"github.com/hitkey-io/medusago/packages/core/utils/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

// SetSecretApiKeyContext mirrors setSecretApiKeyContext: when the request is
// authenticated with a secret API key, req.secret_key_context is set to the
// key's created_by (the user who created the key), which some admin routes
// record instead of the key's id. A key that no longer exists (deleted keys
// are included in the lookup) fails the request with NOT_FOUND.
func SetSecretApiKeyContext(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse, next medusahttp.NextFunction) error {
	if req.AuthContext == nil {
		next(nil)
		return nil
	}
	if t, _ := req.AuthContext.Get("actor_type"); t != apiKeyAuth {
		next(nil)
		return nil
	}
	actorID, _ := req.AuthContext.Get("actor_id")
	q, _ := req.Scope.Resolve(common.ContainerRegistrationKeys.QUERY).(*query.Query)
	f := dal.NewRecord()
	f.Set("id", actorID)
	r, err := q.Graph(req.Ctx(), query.GraphInput{Entity: "api_key", Fields: []string{"created_by"}, Filters: f, WithDeleted: true}, joiner.Options{
		Cache: caching.Enabled(),
	})
	if err != nil {
		next(err)
		return nil
	}
	var apiKey *dal.Record
	if len(r.Data) > 0 {
		apiKey, _ = r.Data[0].(*dal.Record)
	}
	if apiKey == nil {
		next(common.NewMedusaError(common.MedusaErrorTypes.NOT_FOUND, fmt.Sprintf("API key with id %v not found", actorID)))
		return nil
	}
	createdBy, _ := apiKey.Get("created_by")
	ctx := dal.NewRecord()
	ctx.Set("created_by", createdBy)
	req.SecretKeyContext = ctx
	next(nil)
	return nil
}
