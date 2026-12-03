package workflows

import (
	"github.com/hitkey-io/medusago/packages/core/core-flows/src/auth/steps"
	authtypes "github.com/hitkey-io/medusago/packages/core/types/src/auth"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	"github.com/hitkey-io/medusago/packages/core/workflows-sdk/src/utils/composer"
)

// ValidateAuthCallbackWorkflowID mirrors validateAuthCallbackWorkflowId.
const ValidateAuthCallbackWorkflowID = "validate-auth-callback"

// ValidateAuthCallbackWorkflowInput mirrors ValidateAuthCallbackWorkflowInput.
type ValidateAuthCallbackWorkflowInput struct {
	steps.ValidateAuthCallbackStepInput
	// ActorType is the type of actor logging in, such as "user" or "customer".
	ActorType string
}

// ValidateAuthCallbackWorkflow mirrors validateAuthCallbackWorkflow: it
// validates a third-party provider's authentication callback, such as
// GitHub's or Google's. The /auth/{actor_type}/{auth_provider}/callback route
// uses it.
//
// The workflow isn't stored, so what the provider received (its tokens) isn't
// kept in workflow executions, and its result never includes it. The
// authCallbackValidated hook runs after the provider validated the callback,
// before a token is issued, with { actor_type, auth_provider, auth_identity,
// mfa_required, provider_data }. An error thrown in the hook fails the login.
var ValidateAuthCallbackWorkflow = composer.CreateWorkflow(ValidateAuthCallbackWorkflowID,
	func(e *composer.Execution, in ValidateAuthCallbackWorkflowInput) (authtypes.AuthenticationResponse, error) {
		result, err := steps.ValidateAuthCallbackStep.Run(e, in.ValidateAuthCallbackStepInput)
		if err != nil {
			return authtypes.AuthenticationResponse{}, err
		}

		if _, err := composer.When(e, "auth-callback-validated", result.Success && result.AuthIdentity != nil, func() (struct{}, error) {
			hook := dal.NewRecord()
			hook.Set("actor_type", in.ActorType)
			hook.Set("auth_provider", in.AuthProvider)
			hook.Set("auth_identity", result.AuthIdentity)
			hook.Set("mfa_required", result.MfaChallenge != nil)
			if result.ProviderData != nil {
				hook.Set("provider_data", result.ProviderData)
			}
			return struct{}{}, composer.CreateHook(e, "authCallbackValidated", hook)
		}); err != nil {
			return authtypes.AuthenticationResponse{}, err
		}

		// the provider data is secret: it never leaves the workflow
		result.ProviderData = nil
		return result, nil
	})
