package steps

import (
	"context"

	authtypes "github.com/hitkey-io/medusago/packages/core/types/src/auth"
	utilsmodulessdk "github.com/hitkey-io/medusago/packages/core/utils/src/modules-sdk"
	"github.com/hitkey-io/medusago/packages/core/workflows-sdk/src/utils/composer"
)

// ValidateAuthCallbackStepInput mirrors ValidateAuthCallbackStepInput: the
// data to validate a third-party provider's authentication callback.
type ValidateAuthCallbackStepInput struct {
	// AuthProvider is the ID of the auth provider, such as "github".
	AuthProvider string
	// AuthData is the request's data, such as its query and body.
	AuthData authtypes.AuthenticationInput
}

type callbackValidator interface {
	ValidateCallback(ctx context.Context, provider string, in authtypes.AuthenticationInput) authtypes.AuthenticationResponse
}

// ValidateAuthCallbackStepID mirrors validateAuthCallbackStepId.
const ValidateAuthCallbackStepID = "validate-auth-callback"

// ValidateAuthCallbackStep mirrors validateAuthCallbackStep: it validates a
// third-party provider's authentication callback.
var ValidateAuthCallbackStep = composer.CreateStep(ValidateAuthCallbackStepID,
	func(ctx composer.StepExecutionContext, in ValidateAuthCallbackStepInput) (composer.StepResponse[authtypes.AuthenticationResponse], error) {
		service, _ := ctx.Container.Resolve(utilsmodulessdk.AUTH).(callbackValidator)
		return composer.NewStepResponse(service.ValidateCallback(ctx.Context, in.AuthProvider, in.AuthData)), nil
	}, nil)
