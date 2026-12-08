ALTER TABLE recurring_invoices
  ADD COLUMN matter_schedule_approved_by UUID,
  ADD COLUMN last_scheduled_date DATE;
