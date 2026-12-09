// These files are governed by ee/LICENSE, not the Apache License. Use requires an official
// Linchpin build with Finance enabled through the official LawyerLabs licensing service.
// Removing or bypassing the license check is a breach of that license (ee/LICENSE section 7).

package finance

import (
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/lawyerlabs/linchpin/pkg/moduleapi"
)

const Version = "0.1.0"

//go:embed migrations/*.sql
var tenantMigrationFiles embed.FS

// TenantMigrations holds the ledger SQL applied inside each workspace schema.
var TenantMigrations = mustSub(tenantMigrationFiles, "migrations")

//go:embed public
var publicFiles embed.FS

// Migrations is the shared (public) module SQL. The ledger has none, so the directory is empty.
var Migrations = mustSub(publicFiles, "public")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

// Register is called by the ee build's generated imports file.
func Register(h moduleapi.Host) { h.Register(Module()) }

// Module returns the descriptor. Routes run under /modules/finance on the host.
func Module() moduleapi.Module {
	return moduleapi.Module{
		ID:      ID,
		Jobs:    []moduleapi.Job{{Name: "recurring-invoices", Every: 5 * time.Minute, Run: runRecurringInvoices}},
		Version: Version,
		Navigation: []moduleapi.NavigationEntry{
			{Label: "Dashboard", Path: "/finance"},
			{Label: "Quotes", Path: "/finance/quotes"},
			{Label: "Invoices", Path: "/finance/invoices"},
			{Label: "Recurring invoices", Path: "/finance/recurring-invoices"},
			{Label: "Payments", Path: "/finance/payments"},
			{Label: "Banking", Path: "/finance/banking"},
			{Label: "HST workpapers", Path: "/finance/hst"},
			{Label: "Reports", Path: "/finance/reports"},
			{Label: "Reporting groups", Path: "/finance/groups"},
			{Label: "Fixed assets", Path: "/finance/assets"},
			{Label: "Expenses", Path: "/finance/expenses"},
			{Label: "Chart of accounts", Path: "/finance/accounts"},
			{Label: "Journal", Path: "/finance/journal"},
			{Label: "Trial balance", Path: "/finance/trial-balance"},
			{Label: "Tax codes", Path: "/finance/tax-codes"},
		},
		Permissions:      []string{string(moduleapi.PermViewReports), string(moduleapi.PermCreateEntries), string(moduleapi.PermApproveEntries), string(moduleapi.PermManageSettings)},
		Migrations:       Migrations,
		TenantMigrations: TenantMigrations,
		AIReadTools:      []moduleapi.AIReadTool{invoiceReadTool},
		// PermApproveEntries guards ledger-final actions. Template apply/generate with post=true
		// and backfill with apply=true check it in the handler, since the route also serves drafts.
		Routes: []moduleapi.Route{
			{Method: http.MethodGet, Path: "/accounts", Handler: ledger(listAccounts), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/accounts/hierarchy", Handler: ledger(accountHierarchy), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/accounts/{accountID}", Handler: ledger(getAccount), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/accounts", Handler: ledger(createAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPut, Path: "/accounts/{accountID}", Handler: ledger(updateAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/accounts/{accountID}", Handler: ledger(deactivateAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/journal-entries", Handler: ledger(listJournalEntries), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/journal-entries/{entryID}", Handler: ledger(getJournalEntry), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/journal-entries", Handler: ledger(createJournalEntry), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/journal-entries/{entryID}/post", Handler: ledger(postJournalEntry), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodGet, Path: "/journal-entries/{entryID}/evidence", Handler: ledger(listJournalEvidence), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/journal-entries/{entryID}/evidence", Handler: ledger(attachJournalEvidence), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/journal-entries/{entryID}/evidence/{documentID}", Handler: ledger(detachJournalEvidence), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/journal-entries/{entryID}/void", Handler: ledger(voidJournalEntry), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodGet, Path: "/journal-entry-templates", Handler: ledger(listTemplates), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/journal-entry-templates/{templateID}", Handler: ledger(getTemplate), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/journal-entry-templates", Handler: ledger(createTemplate), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/journal-entry-templates/{templateID}/apply", Handler: ledger(applyTemplate), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/journal-entry-templates/{templateID}/generate", Handler: ledger(generateTemplate), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/journal-entry-templates/generate-due", Handler: ledger(generateDueTemplates), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/tax-codes", Handler: ledger(listTaxCodes), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/tax-codes/defaults", Handler: ledger(taxCodeDefaults), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/tax-codes", Handler: ledger(createTaxCode), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodPut, Path: "/tax-codes/{taxCodeID}", Handler: ledger(updateTaxCode), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodPut, Path: "/accounts/{accountID}/tax-code", Handler: ledger(setAccountTaxCode), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodPut, Path: "/contacts/{contactID}/tax-code", Handler: ledger(setContactTaxCode), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/invoices", Handler: ledger(listInvoices), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/invoices/{invoiceID}", Handler: ledger(getInvoice), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/invoices/{invoiceID}/pdf", Handler: ledger(getInvoicePDF), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/invoices", Handler: ledger(createInvoice), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/invoices/{invoiceID}/send", Handler: ledger(sendInvoice), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/invoices/{invoiceID}/void", Handler: ledger(voidInvoice), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/invoices/{invoiceID}/credit-applications", Handler: ledger(listCreditApplications), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/invoices/{invoiceID}/credit-applications", Handler: ledger(applyCredit), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/credit-applications/{applicationID}", Handler: ledger(unapplyCredit), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/payments", Handler: ledger(listPayments), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/payments/unallocated", Handler: ledger(unallocatedPayments), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/payments/{paymentID}", Handler: ledger(getPayment), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/payments", Handler: ledger(createPayment), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/payments/{paymentID}/allocate", Handler: ledger(allocatePayment), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/payments/{paymentID}/reverse", Handler: ledger(reversePayment), Permission: moduleapi.PermCreateEntries},
			// --- quotes ---
			{Method: http.MethodGet, Path: "/quotes", Handler: ledger(listQuotes), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/quotes/{quoteID}", Handler: ledger(getQuote), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/quotes", Handler: ledger(createQuote), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPut, Path: "/quotes/{quoteID}", Handler: ledger(updateQuote), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/quotes/{quoteID}/send", Handler: ledger(sendQuote), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/quotes/{quoteID}/accept", Handler: ledger(acceptQuote), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/quotes/{quoteID}/reject", Handler: ledger(rejectQuote), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/quotes/{quoteID}/convert", Handler: ledger(convertQuote), Permission: moduleapi.PermCreateEntries},
			// --- recurring ---
			{Method: http.MethodGet, Path: "/recurring-invoices", Handler: ledger(listRecurring), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/recurring-invoices/held", Handler: ledger(listHeld), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/recurring-invoices/{recurringID}", Handler: ledger(getRecurring), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/recurring-invoices", Handler: ledger(createRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPut, Path: "/recurring-invoices/{recurringID}", Handler: ledger(updateRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/recurring-invoices/{recurringID}", Handler: ledger(deleteRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/{recurringID}/pause", Handler: ledger(pauseRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/{recurringID}/resume", Handler: ledger(resumeRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/{recurringID}/generate", Handler: ledger(generateRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/generate-due", Handler: ledger(generateDueRecurring), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/from-invoice/{invoiceID}", Handler: ledger(recurringFromInvoice), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/{recurringID}/verify-source", Handler: ledger(verifyRecurringSource), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/settings", Handler: ledger(getSettings), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/settings/default-currency", Handler: ledger(getDefaultCurrency), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/settings/default-currency", Handler: ledger(updateDefaultCurrency), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/periods", Handler: ledger(listPeriodCloses), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/periods/close", Handler: ledger(closePeriod), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodPost, Path: "/periods/reopen", Handler: ledger(reopenPeriod), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodGet, Path: "/reports/trial-balance", Handler: ledger(trialBalance), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/account-balance/{accountID}", Handler: ledger(accountBalance), Permission: moduleapi.PermViewReports},
			// --- expenses ---
			{Method: http.MethodGet, Path: "/expenses", Handler: ledger(listExpenses), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/expenses", Handler: ledger(createExpense), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/expenses/{expenseID}", Handler: ledger(getExpense), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/expenses/{expenseID}/submit", Handler: ledger(submitExpense), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/expenses/{expenseID}/approve", Handler: ledger(approveExpense), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodPost, Path: "/expenses/{expenseID}/reject", Handler: ledger(rejectExpense), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodPost, Path: "/expenses/{expenseID}/post", Handler: ledger(postExpense), Permission: moduleapi.PermApproveEntries},
			{Method: http.MethodGet, Path: "/expenses/{expenseID}/receipts", Handler: ledger(listExpenseReceipts), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/expenses/{expenseID}/receipts", Handler: ledger(attachExpenseReceipt), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/expenses/{expenseID}/receipts/{documentID}", Handler: ledger(detachExpenseReceipt), Permission: moduleapi.PermCreateEntries},
			// --- banking ---
			{Method: http.MethodGet, Path: "/bank-accounts", Handler: ledger(listBankAccounts), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-accounts", Handler: ledger(createBankAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-accounts/{accountID}", Handler: ledger(getBankAccount), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/bank-accounts/{accountID}", Handler: ledger(updateBankAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/bank-accounts/{accountID}", Handler: ledger(deleteBankAccount), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-accounts/{accountID}/transactions", Handler: ledger(listBankTransactions), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-accounts/{accountID}/import", Handler: ledger(importBankTransactions), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-accounts/{accountID}/import-history", Handler: ledger(listImportHistory), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/assets/import", Handler: ledger(importAssetsCSV), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/expenses/import", Handler: ledger(importExpensesCSV), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/recurring-invoices/import", Handler: ledger(importRecurringCSV), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/categorize", Handler: ledger(categorizeBankTransactions), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/uncategorize", Handler: ledger(uncategorizeBankTransactions), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-transactions/{transactionID}", Handler: ledger(getBankTransaction), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-transactions/{transactionID}/review", Handler: ledger(reviewBankTransaction), Permission: moduleapi.PermCreateEntries},
			// --- reports ---
			{Method: http.MethodGet, Path: "/dashboard", Handler: ledger(financeDashboard), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/balance-sheet", Handler: ledger(balanceSheet), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/income-statement", Handler: ledger(incomeStatement), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/general-ledger", Handler: ledger(generalLedger), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/aged-receivables", Handler: ledger(agedReceivables), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/aged-payables", Handler: ledger(agedPayables), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/cash-flow", Handler: ledger(cashFlow), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/cash-forecast", Handler: ledger(cashForecast), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/reports/contact-balances", Handler: ledger(contactBalances), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/contacts/{contactID}/statement", Handler: ledger(contactStatement), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/contacts/{contactID}/balance-confirmation", Handler: ledger(balanceConfirmation), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/ledger-checks", Handler: ledger(ledgerChecks), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/ledger/backfill", Handler: ledger(backfillLedger), Permission: moduleapi.PermManageSettings},
			// --- reporting groups (ADR-014): the host checks ownership of every member firm ---
			{Method: http.MethodGet, Path: "/groups", Handler: group(listGroups), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/groups", Handler: group(createGroup), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/groups/{groupID}", Handler: group(getGroup), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/groups/{groupID}", Handler: group(updateGroup), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodDelete, Path: "/groups/{groupID}", Handler: group(deleteGroup), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/groups/{groupID}/consolidation", Handler: group(getGroupConsolidation), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/groups/{groupID}/consolidation", Handler: group(putGroupConsolidation), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/groups/{groupID}/reports/trial-balance", Handler: group(groupTrialBalance), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/groups/{groupID}/reports/consolidated-trial-balance", Handler: group(groupConsolidatedTrialBalance), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/groups/{groupID}/reports/consolidated-balance-sheet", Handler: group(groupConsolidatedBalanceSheet), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/groups/{groupID}/reports/consolidated-income-statement", Handler: group(groupConsolidatedIncomeStatement), Permission: moduleapi.PermViewReports},
			// --- banking part 2 ---
			{Method: http.MethodGet, Path: "/bank-match-rules", Handler: ledger(listBankMatchRules), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-match-rules", Handler: ledger(createBankMatchRule), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-match-rules/{ruleID}", Handler: ledger(getBankMatchRule), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/bank-match-rules/{ruleID}", Handler: ledger(updateBankMatchRule), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/bank-match-rules/{ruleID}", Handler: ledger(deleteBankMatchRule), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/{transactionID}/match", Handler: ledger(matchBankTransaction), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/bank-transactions/{transactionID}/match", Handler: ledger(unmatchBankTransaction), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/{transactionID}/match-journal", Handler: ledger(matchBankJournal), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/bank-transactions/{transactionID}/match-journal", Handler: ledger(unmatchBankJournal), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/{transactionID}/match-transfer", Handler: ledger(matchBankTransfer), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-transactions/{transactionID}/match-suggestions", Handler: ledger(getMatchSuggestions), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-accounts/{accountID}/auto-match", Handler: ledger(autoMatchTransactions), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/bank-transactions/{transactionID}/create-payment", Handler: ledger(createPaymentFromTransaction), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-reconciliations", Handler: ledger(listReconciliations), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-reconciliations", Handler: ledger(saveDraftReconciliation), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPut, Path: "/bank-reconciliations/{reconciliationID}", Handler: ledger(saveDraftReconciliation), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/bank-reconciliations/{reconciliationID}", Handler: ledger(getReconciliation), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/bank-reconciliations/{reconciliationID}/complete", Handler: ledger(completeReconciliation), Permission: moduleapi.PermApproveEntries},
			// --- hst ---
			{Method: http.MethodGet, Path: "/tax/hst/workpapers", Handler: ledger(listHSTWorkpapers), Permission: moduleapi.PermViewReports},
			{Method: http.MethodGet, Path: "/tax/hst/workpapers/{workpaperID}", Handler: ledger(getHSTWorkpaper), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/tax/hst/workpapers", Handler: ledger(prepareHSTWorkpaper), Permission: moduleapi.PermCreateEntries},
			// HST approval files a return, not a ledger entry, so it stays on PermManageSettings (owner and admin).
			{Method: http.MethodPost, Path: "/tax/hst/workpapers/{workpaperID}/approve", Handler: ledger(approveHSTWorkpaper), Permission: moduleapi.PermManageSettings},
			{Method: http.MethodGet, Path: "/tax/hst/workpapers/{workpaperID}/export", Handler: ledger(exportHSTWorkpaper), Permission: moduleapi.PermViewReports},
			// --- assets ---
			{Method: http.MethodGet, Path: "/asset-categories", Handler: ledger(listAssetCategories), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/asset-categories", Handler: ledger(createAssetCategory), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/asset-categories/{categoryID}", Handler: ledger(getAssetCategory), Permission: moduleapi.PermViewReports},
			{Method: http.MethodDelete, Path: "/asset-categories/{categoryID}", Handler: ledger(deleteAssetCategory), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/assets", Handler: ledger(listAssets), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPost, Path: "/assets", Handler: ledger(createAsset), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/assets/{assetID}", Handler: ledger(getAsset), Permission: moduleapi.PermViewReports},
			{Method: http.MethodPut, Path: "/assets/{assetID}", Handler: ledger(updateAsset), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodDelete, Path: "/assets/{assetID}", Handler: ledger(deleteAsset), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/assets/{assetID}/activate", Handler: ledger(activateAsset), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/assets/{assetID}/dispose", Handler: ledger(disposeAsset), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodPost, Path: "/assets/{assetID}/depreciation", Handler: ledger(recordDepreciation), Permission: moduleapi.PermCreateEntries},
			{Method: http.MethodGet, Path: "/assets/{assetID}/depreciation", Handler: ledger(getDepreciationHistory), Permission: moduleapi.PermViewReports},
		},
	}
}
