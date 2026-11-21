package steps

import (
	. "github.com/hitkey-io/medusago/packages/core/core-flows/src/cart/utils"
	"github.com/hitkey-io/medusago/packages/core/utils/src/common"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
	"github.com/hitkey-io/medusago/packages/core/workflows-sdk/src/utils/composer"
)

// ValidateCartTaxCountryStepInput mirrors ValidateCartTaxCountryStepInput.
type ValidateCartTaxCountryStepInput struct {
	Cart *dal.Record `json:"cart"`
}

// ValidateCartTaxCountryStepID mirrors validateCartTaxCountryStepId.
const ValidateCartTaxCountryStepID = "validate-cart-tax-country"

// ValidateCartTaxCountryStep mirrors validateCartTaxCountryStep: the shipping
// address of a cart whose region calculates taxes automatically must have a
// country when the cart has taxable items or shipping methods.
var ValidateCartTaxCountryStep = composer.CreateStep(ValidateCartTaxCountryStepID,
	func(ctx composer.StepExecutionContext, in ValidateCartTaxCountryStepInput) (composer.StepResponse[any], error) {
		cart := in.Cart
		isTaxable := len(Records(Get(cart, "shipping_methods"))) > 0
		if !isTaxable {
			for _, item := range Records(Get(cart, "items")) {
				if !Truthy(Get(item, "is_giftcard")) {
					isTaxable = true
					break
				}
			}
		}
		region := Rec(cart, "region")
		address := Rec(cart, "shipping_address")
		if region != nil && Truthy(Get(region, "automatic_taxes")) &&
			len(Records(Get(region, "countries"))) > 0 &&
			isTaxable &&
			address != nil &&
			!Truthy(Get(address, "country_code")) {
			return composer.StepResponse[any]{}, common.NewMedusaError(common.MedusaErrorTypes.INVALID_DATA,
				"Cannot complete a cart whose shipping address has no country, as it's required to calculate taxes")
		}
		return composer.NewStepResponse[any](nil), nil
	}, nil)
