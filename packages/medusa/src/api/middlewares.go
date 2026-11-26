// Package api mirrors @medusajs/medusa/src/api: the route files and the
// middlewares of defineMiddlewares, in upstream order.
package api

import (
	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/framework/src/http/middlewares"
	apikeys "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/api-keys"
	admincampaigns "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/campaigns"
	adminclaims "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/claims"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/collections"
	currencies "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/currencies"
	customergroups "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/customer-groups"
	admincustomers "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/customers"
	admindraftorders "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/draft-orders"
	adminexchanges "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/exchanges"
	fulfillmentproviders "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/fulfillment-providers"
	fulfillmentsets "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/fulfillment-sets"
	adminfulfillments "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/fulfillments"
	adminindex "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/index"
	inventoryitems "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/inventory-items"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/invites"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/layouts/configurations"
	layoutzoneconfiguration "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/layouts/zone_/configuration"
	adminlocales "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/locales"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/notifications"
	adminorderchanges "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/order-changes"
	adminorderedits "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/order-edits"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/orders"
	adminpcsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/payment-collections"
	adminpaymentsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/payments"
	pricelists "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/price-lists"
	pricepreferences "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/price-preferences"
	productcategories "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/product-categories"
	productoptions "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/product-options"
	producttags "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/product-tags"
	producttypes "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/product-types"
	productvariants "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/product-variants"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/products"
	adminpromotions "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/promotions"
	propertylabels "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/property-labels"
	refundreasons "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/refund-reasons"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/regions"
	adminreservations "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/reservations"
	returnreasons "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/return-reasons"
	adminreturns "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/returns"
	saleschannels "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/sales-channels"
	adminsearch "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/search"
	searchindexes "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/search-indexes"
	shippingoptiontypes "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/shipping-option-types"
	shippingoptions "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/shipping-options"
	shippingprofiles "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/shipping-profiles"
	stocklocations "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/stock-locations"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/stores"
	taxproviders "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/tax-providers"
	taxrates "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/tax-rates"
	taxregions "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/tax-regions"
	admintranslations "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/translations"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/uploads"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/users"
	viewsconfigurations "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/views/entity_/configurations"
	workflowsexecutions "github.com/hitkey-io/medusago/packages/medusa/src/api/admin/workflows-executions"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/auth"
	cloudauthusers "github.com/hitkey-io/medusago/packages/medusa/src/api/cloud/auth/users"
	hookspaymentprovider "github.com/hitkey-io/medusago/packages/medusa/src/api/hooks/payment/provider_"
	storecartsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/carts"
	storecollectionsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/collections"
	storecurrenciesmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/currencies"
	storecustomersmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/customers"
	storelocales "github.com/hitkey-io/medusago/packages/medusa/src/api/store/locales"
	storeordersmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/orders"
	storepaymentcollectionsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/payment-collections"
	storepaymentprovidersmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/payment-providers"
	storecategoriesmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/product-categories"
	storeoptionsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/product-options"
	storetagsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/product-tags"
	storetypesmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/product-types"
	storevariantsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/product-variants"
	storeproductsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/products"
	storeregionsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/regions"
	storereasonsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/return-reasons"
	storereturnsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/returns"
	storesearch "github.com/hitkey-io/medusago/packages/medusa/src/api/store/search"
	storeshippingoptionsmw "github.com/hitkey-io/medusago/packages/medusa/src/api/store/shipping-options"
)

// Middlewares mirrors the default export of middlewares.ts.
func Middlewares() []medusahttp.MiddlewareRoute {
	var out []medusahttp.MiddlewareRoute
	// upstream: { matcher: "/admin{*splat}", middlewares: [setSecretApiKeyContext] },
	// the first admin entry after the store ones (a global middleware: no methods)
	out = append(out, medusahttp.MiddlewareRoute{Matcher: "/admin{*splat}", Middlewares: []medusahttp.MiddlewareFunction{middlewares.SetSecretApiKeyContext}})
	// upstream order: ...auth, ..., regions, users, ..., stores, ..., sales channels
	out = append(out, auth.AuthRoutesMiddlewares...)
	out = append(out, regions.AdminRegionRoutesMiddlewares...)
	out = append(out, users.AdminUserRoutesMiddlewares...)
	out = append(out, invites.AdminInviteRoutesMiddlewares...)
	out = append(out, uploads.Middlewares...)
	out = append(out, storecartsmw.Middlewares...)
	out = append(out, storecustomersmw.Middlewares...)
	out = append(out, storeregionsmw.Middlewares...)
	out = append(out, storecurrenciesmw.Middlewares...)
	out = append(out, storecollectionsmw.Middlewares...)
	out = append(out, storecategoriesmw.Middlewares...)
	out = append(out, storetagsmw.Middlewares...)
	out = append(out, storetypesmw.Middlewares...)
	out = append(out, storereasonsmw.Middlewares...)
	out = append(out, storeoptionsmw.Middlewares...)
	out = append(out, storepaymentprovidersmw.Middlewares...)
	out = append(out, storepaymentcollectionsmw.Middlewares...)
	out = append(out, storeordersmw.Middlewares...)
	out = append(out, storereturnsmw.Middlewares...)
	out = append(out, adminpaymentsmw.Middlewares...)
	out = append(out, adminpcsmw.Middlewares...)
	out = append(out, storeshippingoptionsmw.Middlewares...)
	out = append(out, storeproductsmw.Middlewares...)
	out = append(out, storevariantsmw.Middlewares...)
	out = append(out, stores.AdminStoreRoutesMiddlewares...)
	out = append(out, products.AdminProductRoutesMiddlewares...)
	out = append(out, productvariants.Middlewares...)
	out = append(out, pricepreferences.Middlewares...)
	out = append(out, collections.Middlewares...)
	out = append(out, saleschannels.AdminSalesChannelRoutesMiddlewares...)
	out = append(out, producttypes.Middlewares...)
	out = append(out, producttags.Middlewares...)
	out = append(out, productoptions.Middlewares...)
	out = append(out, notifications.AdminNotificationRoutesMiddlewares...)
	out = append(out, orders.AdminOrderRoutesMiddlewares...)
	out = append(out, adminreturns.AdminReturnRoutesMiddlewares...)
	out = append(out, adminclaims.AdminClaimRoutesMiddlewares...)
	out = append(out, adminexchanges.AdminExchangeRoutesMiddlewares...)
	out = append(out, adminorderedits.AdminOrderEditRoutesMiddlewares...)
	out = append(out, admindraftorders.AdminDraftOrderRoutesMiddlewares...)
	out = append(out, adminfulfillments.AdminFulfillmentsRoutesMiddlewares...)
	out = append(out, adminorderchanges.AdminOrderChangesMiddlewares...)
	out = append(out, productcategories.Middlewares...)
	out = append(out, configurations.LayoutConfigurationListRoutesMiddlewares...)
	out = append(out, currencies.Middlewares...)
	out = append(out, pricelists.Middlewares...)
	out = append(out, adminpromotions.Middlewares...)
	out = append(out, admincampaigns.Middlewares...)
	out = append(out, workflowsexecutions.Middlewares...)
	out = append(out, stocklocations.Middlewares...)
	out = append(out, inventoryitems.Middlewares...)
	out = append(out, adminreservations.Middlewares...)
	out = append(out, taxrates.Middlewares...)
	out = append(out, taxregions.Middlewares...)
	out = append(out, taxproviders.Middlewares...)
	out = append(out, fulfillmentsets.Middlewares...)
	out = append(out, shippingprofiles.Middlewares...)
	out = append(out, shippingoptions.Middlewares...)
	out = append(out, shippingoptiontypes.Middlewares...)
	out = append(out, fulfillmentproviders.Middlewares...)
	out = append(out, apikeys.Middlewares...)
	out = append(out, admincustomers.Middlewares...)
	out = append(out, customergroups.Middlewares...)
	out = append(out, returnreasons.Middlewares...)
	out = append(out, refundreasons.Middlewares...)
	out = append(out, hookspaymentprovider.Middlewares...)
	out = append(out, propertylabels.AdminPropertyLabelsMiddlewares...)
	out = append(out, admintranslations.Middlewares...)
	out = append(out, adminlocales.Middlewares...)
	out = append(out, storelocales.Middlewares...)
	out = append(out, storesearch.Middlewares...)
	out = append(out, viewsconfigurations.Middlewares...)
	out = append(out, layoutzoneconfiguration.Middlewares...)
	out = append(out, cloudauthusers.Middlewares...)
	out = append(out, adminindex.AdminIndexRoutesMiddlewares...)
	out = append(out, adminsearch.AdminSearchRoutesMiddlewares...)
	out = append(out, searchindexes.AdminSearchIndexRoutesMiddlewares...)
	return out
}
