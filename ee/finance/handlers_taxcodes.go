package finance

import (
	"context"
	"net/http"

	"github.com/lawyerlabs/linchpin/ee/finance/internal/taxcodes"
)

func (c *call) taxCodes() *taxcodes.Service { return taxcodes.NewServiceWithGORM(c.tx) }

func listTaxCodes(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	codes, err := c.taxCodes().List(r.Context(), c.schema, c.tenantID, r.URL.Query().Get("include_inactive") == "true")
	return http.StatusOK, codes, err
}

func taxCodeDefaults(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	defaults, err := c.taxCodes().Defaults(r.Context(), c.schema, c.tenantID)
	return http.StatusOK, defaults, err
}

func createTaxCode(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	var req taxcodes.CreateRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	code, err := c.taxCodes().Create(r.Context(), c.schema, c.tenantID, &req)
	return http.StatusCreated, code, err
}

func updateTaxCode(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	id, err := pathUUID(r, "taxCodeID")
	if err != nil {
		return 0, nil, err
	}
	var req taxcodes.UpdateRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	code, err := c.taxCodes().Update(r.Context(), c.schema, c.tenantID, id, &req)
	return http.StatusOK, code, err
}

// setAccountTaxCode and setContactTaxCode set or clear an owner's default code.
func setAccountTaxCode(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return setDefaultTaxCode(c, w, r, "accountID", c.taxCodes().SetAccountDefault)
}

func setContactTaxCode(c *call, w http.ResponseWriter, r *http.Request) (int, any, error) {
	return setDefaultTaxCode(c, w, r, "contactID", c.taxCodes().SetContactDefault)
}

func setDefaultTaxCode(c *call, w http.ResponseWriter, r *http.Request, param string,
	set func(ctx context.Context, schema, tenantID, ownerID string, taxCodeID *string) error) (int, any, error) {
	ownerID, err := pathUUID(r, param)
	if err != nil {
		return 0, nil, err
	}
	var req taxcodes.SetDefaultRequest
	if err := decodeBody(w, r, &req); err != nil {
		return 0, nil, err
	}
	if req.TaxCodeID != nil {
		if _, err := parseUUID("tax_code_id", *req.TaxCodeID); err != nil {
			return 0, nil, err
		}
	}
	if err := set(r.Context(), c.schema, c.tenantID, ownerID, req.TaxCodeID); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]string{"status": "updated"}, nil
}
