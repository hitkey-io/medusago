package configurations

import (
	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	httputils "github.com/hitkey-io/medusago/packages/core/framework/src/http/utils"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/views/entity_/columns"
)

func mws(fns ...medusahttp.MiddlewareFunction) []medusahttp.MiddlewareFunction { return fns }

// ViewConfigurationRoutesMiddlewares mirrors viewConfigurationRoutesMiddlewares
// (ensureViewEntityReadable is a no-op without RBAC; the authorizeIfNecessary
// checks of system defaults are RBAC policies, not ported).
var ViewConfigurationRoutesMiddlewares = []medusahttp.MiddlewareRoute{
	{Methods: []string{"GET", "POST", "DELETE"}, Matcher: "/admin/views/{*splat}/configurations{*splat}", Middlewares: mws(EnsureViewConfigurationsEnabled)},
	{Methods: []string{"GET"}, Matcher: "/admin/views/:entity/configurations", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(AdminGetViewConfigurationsParams, RetrieveViewConfigurationList),
	)},
	{Methods: []string{"POST"}, Matcher: "/admin/views/:entity/configurations", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(AdminGetViewConfigurationParams, RetrieveViewConfiguration),
		httputils.ValidateAndTransformBody(httputils.Schema(AdminCreateViewConfiguration)),
	)},
	{Methods: []string{"GET"}, Matcher: "/admin/views/:entity/configurations/:id", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(AdminGetViewConfigurationParams, RetrieveViewConfiguration),
	)},
	{Methods: []string{"POST"}, Matcher: "/admin/views/:entity/configurations/:id", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(AdminGetViewConfigurationParams, RetrieveViewConfiguration),
		httputils.ValidateAndTransformBody(httputils.Schema(AdminUpdateViewConfiguration)),
	)},
	{Methods: []string{"GET"}, Matcher: "/admin/views/:entity/configurations/active", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(AdminGetActiveViewConfigurationParams, RetrieveViewConfiguration),
	)},
	{Methods: []string{"POST"}, Matcher: "/admin/views/:entity/configurations/active", Middlewares: mws(
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformBody(httputils.Schema(AdminSetActiveViewConfiguration)),
	)},
	{Methods: []string{"DELETE"}, Matcher: "/admin/views/:entity/configurations/:id", Middlewares: mws(
		EnsureViewEntityReadable,
	)},
}

// EntitiesRoutesMiddlewares mirrors entitiesRoutesMiddlewares.
var EntitiesRoutesMiddlewares = []medusahttp.MiddlewareRoute{
	{Methods: []string{"GET"}, Matcher: "/admin/views/entities", Middlewares: mws(EnsureViewConfigurationsEnabled)},
}

// ColumnRoutesMiddlewares mirrors columnRoutesMiddlewares.
var ColumnRoutesMiddlewares = []medusahttp.MiddlewareRoute{
	{Methods: []string{"GET", "POST"}, Matcher: "/admin/views/{*splat}/columns", Middlewares: mws(EnsureViewConfigurationsEnabled)},
	{Methods: []string{"GET"}, Matcher: "/admin/views/:entity/columns", Middlewares: mws(
		EnsureViewConfigurationsEnabled,
		EnsureViewEntityReadable,
		httputils.ValidateAndTransformQuery(columns.AdminGetColumnsParams, httputils.QueryConfig{}),
	)},
}

// Middlewares are the view route middlewares in upstream order
// (configurations, entities, columns).
var Middlewares = append(append(append([]medusahttp.MiddlewareRoute{}, ViewConfigurationRoutesMiddlewares...), EntitiesRoutesMiddlewares...), ColumnRoutesMiddlewares...)
