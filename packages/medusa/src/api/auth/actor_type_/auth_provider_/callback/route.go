// Package callback mirrors api/auth/[actor_type]/[auth_provider]/callback.
package callback

import (
	authsteps "github.com/hitkey-io/medusago/packages/core/core-flows/src/auth/steps"
	authworkflows "github.com/hitkey-io/medusago/packages/core/core-flows/src/auth/workflows"
	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/utils/src/common"
	authprovider "github.com/hitkey-io/medusago/packages/medusa/src/api/auth/actor_type_/auth_provider_"
	authutils "github.com/hitkey-io/medusago/packages/medusa/src/api/auth/utils"
)

// GET mirrors GET: the provider validates the callback (the input carries
// no actor_type).
func GET(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse) error {
	actorType := req.Params["actor_type"]
	provider := req.Params["auth_provider"]
	requiresActorAssociation := authutils.IsActorAssociationRequired(authutils.ConfigOf(req.Scope), provider)
	in := authprovider.AuthenticationInputFrom(req)
	in.ActorType = ""
	result, err := authworkflows.ValidateAuthCallbackWorkflow.Run(req.Ctx(), req.Scope, authworkflows.ValidateAuthCallbackWorkflowInput{
		ValidateAuthCallbackStepInput: authsteps.ValidateAuthCallbackStepInput{AuthProvider: provider, AuthData: in},
		ActorType:                     actorType,
	})
	if err != nil {
		return err
	}
	if result.Success && result.AuthIdentity != nil {
		associated := true
		if requiresActorAssociation {
			am, _ := result.AuthIdentity.Get("app_metadata")
			associated = false
			if r, ok := am.(interface{ Get(string) (any, bool) }); ok {
				v, _ := r.Get(actorType + "_id")
				associated = v != nil && v != ""
			}
		}
		if associated {
			body, err := authutils.GenerateJwtTokenWithChecks(req.Ctx(), req.Scope, result.AuthIdentity, result.MfaChallenge, actorType, provider)
			if err != nil {
				return err
			}
			return res.JSON(body)
		}
	}
	msg := "Authentication failed"
	if !requiresActorAssociation && result.Error != "" {
		msg = result.Error
	}
	return common.NewMedusaError(common.MedusaErrorTypes.UNAUTHORIZED, msg)
}

// POST mirrors POST.
func POST(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse) error {
	return GET(req, res)
}

// Route is the route file.
var Route = medusahttp.Route{GET: GET, POST: POST}
