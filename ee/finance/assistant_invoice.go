package finance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/auth"
	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
	"gorm.io/gorm"
)

var invoiceReadTool = moduleapi.AIReadTool{
	Definition: moduleapi.ToolDef{Type: "function", Function: moduleapi.ToolFunction{
		Name: "get_invoice", Description: "Read a visible invoice by UUID.",
		Parameters: map[string]any{"type": "object", "required": []string{"invoice_id"},
			"properties": map[string]any{"invoice_id": map[string]any{"type": "string", "format": "uuid"}}},
	}},
	Invoke: readInvoiceTool,
}

func readInvoiceTool(ctx context.Context, host moduleapi.Services, arguments json.RawMessage) (json.RawMessage, error) {
	claims, ok := auth.GetClaims(ctx)
	ledger, ledgerOK := host.(Services)
	var args struct {
		ID string `json:"invoice_id"`
	}
	if !ok || !ledgerOK || json.Unmarshal(arguments, &args) != nil || uuid.Validate(args.ID) != nil {
		return nil, moduleapi.ErrNotFound
	}
	var result json.RawMessage
	err := ledger.ReadLedger(ctx, func(tx *gorm.DB, schema string) error {
		c := call{tx: tx, schema: schema, tenantID: claims.TenantID, userID: claims.UserID}
		invoice, err := c.invoices().GetSummary(ctx, schema, claims.TenantID, claims.UserID, args.ID)
		if err != nil {
			return err
		}
		result, err = json.Marshal(map[string]string{
			"invoice_number": invoice.InvoiceNumber,
			"status":         string(invoice.Status),
			"currency":       invoice.Currency,
			"due_date":       invoice.DueDate.Format(time.DateOnly),
			"total":          invoice.Total.String(),
		})
		return err
	})
	if err != nil {
		return nil, moduleapi.ErrNotFound
	}
	return result, nil
}
