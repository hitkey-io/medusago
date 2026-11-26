// Package fulfillments mirrors api/admin/orders/[id]/fulfillments.
package fulfillments

import (
	"github.com/hitkey-io/medusago/packages/core/core-flows/src/order/workflows"
	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/orders"
)

// POST mirrors POST /admin/orders/:id/fulfillments.
func POST(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse) error {
	in := orders.BodyCopy(req)
	in.Set("order_id", req.Params["id"])
	in.Set("created_by", orders.CreatorID(req))
	if _, err := workflows.CreateOrderFulfillmentWorkflow.Run(req.Ctx(), req.Scope, workflows.CreateOrderFulfillmentInput{OrderID: req.Params["id"], Input: in}); err != nil {
		return err
	}
	return orders.RespondOrder(req, res, req.Params["id"])
}

// Route is route.ts.
var Route = medusahttp.Route{POST: POST}
