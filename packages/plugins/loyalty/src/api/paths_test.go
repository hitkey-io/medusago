package api_test

import (
	"testing"

	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	coreapi "github.com/hitkey-io/medusago/packages/medusa/src/api"
	"github.com/hitkey-io/medusago/packages/plugins/loyalty/src/api"
)

// Every route and middleware matcher of the core and loyalty APIs must be
// accepted by path-to-regexp 8 (router) and 9 (RoutesFinder), or the API
// fails to load like upstream does on Express 5.
func TestMatchersLoadOnExpress5(t *testing.T) {
	routes := append(coreapi.Routes(), api.Routes()...)
	mws := append(coreapi.Middlewares(), api.Middlewares()...)
	enabled := func(string) bool { return true }
	err := medusahttp.LoadAPI(medusahttp.NewApp(), medusahttp.ApiLoaderOptions{
		Routes:           routes,
		Middlewares:      mws,
		IsFeatureEnabled: enabled,
		BodyParser: func(string, *medusahttp.BodyParserConfig) medusahttp.MiddlewareFunction {
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}
