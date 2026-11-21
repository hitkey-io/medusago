// Package id_ mirrors api/admin/notifications/[id]/route.ts.
package id_

import (
	"fmt"

	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	httputils "github.com/hitkey-io/medusago/packages/core/framework/src/http/utils"
	"github.com/hitkey-io/medusago/packages/core/utils/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	"github.com/hitkey-io/medusago/packages/medusa/src/api/admin/notifications"
)

// GET mirrors GET: a feed notification of another user is not found.
func GET(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse) error {
	f := dal.NewRecord()
	f.Set("id", req.Params["id"])
	n, err := httputils.RefetchEntity(req.Ctx(), req.Scope, "notification", notifications.ScopeFeedToActor(req, f), req.QueryConfig.Fields)
	if err != nil {
		return err
	}
	if n == nil {
		return common.NewMedusaError(common.MedusaErrorTypes.NOT_FOUND, fmt.Sprintf("Notification with id: %s was not found", req.Params["id"]))
	}
	out := dal.NewRecord()
	out.Set("notification", n)
	return res.Status(200).JSON(out)
}

// Route is the route file.
var Route = medusahttp.Route{GET: GET}
