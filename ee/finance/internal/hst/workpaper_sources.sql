WITH period AS (
      SELECT * FROM %.journal_entries WHERE tenant_id=@tenant AND entry_date BETWEEN @start AND @end AND status IN ('POSTED','VOIDED')
        AND COALESCE(source_type,'') NOT IN ('YEAR_END_CARRY_FORWARD','YEAR_END_CARRY_FORWARD_REVERSAL')
    ), manual_candidates AS (
      SELECT j.id, encode(sha256(convert_to(jsonb_build_array(to_jsonb(j),
        jsonb_agg(jsonb_build_array(to_jsonb(l),a.code,a.account_type,t.kind) ORDER BY l.id))::text,'UTF8')),'hex') digest
      FROM period j JOIN %.journal_entry_lines l ON l.journal_entry_id=j.id AND l.tenant_id=j.tenant_id
      JOIN %.accounts a ON a.id=l.account_id AND a.tenant_id=j.tenant_id
      LEFT JOIN %.tax_codes t ON t.id=l.tax_code_id AND t.tenant_id=j.tenant_id
      WHERE COALESCE(j.source_type,'') IN ('','MANUAL','PAYROLL','PAYROLL_PROVIDER') AND j.source_id IS NULL AND j.status='POSTED'
      GROUP BY j.id,to_jsonb(j)
      HAVING BOOL_OR(a.account_type='EXPENSE') AND BOOL_AND(a.account_type<>'REVENUE'
        AND a.code NOT IN ('1210','2200') AND l.currency='CAD' AND l.exchange_rate=1
        AND COALESCE(l.tax_rate,0)=0 AND (l.tax_code_id IS NULL OR COALESCE(t.kind='OUT_OF_SCOPE',false)))
    ), settlement_legs AS (
      SELECT j.id, j.entry_date, j.tenant_id,
        encode(sha256(convert_to(jsonb_build_array(to_jsonb(j),jsonb_agg(to_jsonb(l) ORDER BY l.id))::text,'UTF8')),'hex') AS journal_digest,
        (array_agg(l.account_id) FILTER (WHERE a.code NOT IN ('1210','2200')))[1] AS cash_account,
        SUM(l.base_debit-l.base_credit) FILTER (WHERE a.code NOT IN ('1210','2200')) AS cash_amount
      FROM period j JOIN %.journal_entry_lines l ON l.journal_entry_id=j.id AND l.tenant_id=j.tenant_id
      JOIN %.accounts a ON a.id=l.account_id AND a.tenant_id=j.tenant_id
      WHERE COALESCE(j.source_type,'') IN ('','MANUAL','HST_REMITTANCE','HST_REFUND') AND j.source_id IS NULL AND j.status='POSTED'
      GROUP BY j.id,j.entry_date,j.tenant_id,to_jsonb(j)
      HAVING COUNT(*) BETWEEN 2 AND 3 AND COUNT(*)=COUNT(DISTINCT l.account_id)
        AND COUNT(*) FILTER (WHERE a.code NOT IN ('1210','2200'))=1
        AND SUM(l.base_debit-l.base_credit)=0 AND BOOL_AND(l.currency='CAD' AND l.exchange_rate=1
          AND l.tax_code_id IS NULL AND COALESCE(l.tax_rate,0)=0
          AND CASE
          WHEN a.code IN ('2200','1210') THEN
              (CASE WHEN a.code='2200' THEN a.account_type='LIABILITY' AND l.base_debit>0 AND l.base_credit=0
                    ELSE a.account_type='ASSET' AND l.base_credit>0 AND l.base_debit=0 END)
              AND l.base_debit+l.base_credit <= COALESCE((SELECT SUM(CASE WHEN a.code='2200'
                  THEN p.base_credit-p.base_debit ELSE p.base_debit-p.base_credit END) FROM %.journal_entry_lines p
                  JOIN %.journal_entries pj ON pj.id=p.journal_entry_id AND pj.tenant_id=p.tenant_id
                  WHERE p.account_id=l.account_id AND p.tenant_id=j.tenant_id AND pj.status IN ('POSTED','VOIDED')
                  AND (pj.entry_date,pj.posted_at,pj.id)<(j.entry_date,j.posted_at,j.id)),0)
          ELSE a.account_type='ASSET' AND EXISTS(SELECT FROM %.bank_accounts ba WHERE ba.tenant_id=j.tenant_id
                AND ba.currency='CAD' AND ba.gl_account_id=l.account_id) AND l.base_debit+l.base_credit>0 END)
    ), candidates AS (
      SELECT s.*, (SELECT CASE WHEN count(*)=1 THEN min(t.id::text) END
        FROM %.bank_transactions t JOIN %.bank_accounts ba ON ba.id=t.bank_account_id AND ba.tenant_id=t.tenant_id
        WHERE t.tenant_id=s.tenant_id AND ba.gl_account_id=s.cash_account AND t.currency='CAD' AND t.amount=s.cash_amount
          AND t.transaction_date=s.entry_date AND t.matched_payment_id IS NULL AND COALESCE(t.match_status,'')<>'EXCLUDED'
          AND NOT EXISTS(SELECT FROM %.bank_transfer_matches tr WHERE tr.tenant_id=t.tenant_id AND t.id IN(tr.transaction_id,tr.counterparty_transaction_id))
          AND (t.journal_entry_id IS NULL OR t.journal_entry_id=s.id)) AS bank_id
      FROM settlement_legs s
    ), settlement_candidates AS (
      SELECT c.id,c.bank_id,encode(sha256(convert_to(jsonb_build_array(c.journal_digest,to_jsonb(t))::text,'UTF8')),'hex') journal_digest
      FROM candidates c JOIN %.bank_transactions t ON t.id::text=c.bank_id AND t.tenant_id=c.tenant_id
      WHERE NOT EXISTS(SELECT FROM candidates other WHERE other.bank_id=c.bank_id AND other.id<>c.id)
    ), pairs AS (
      SELECT p.id original,r.id reversal FROM period p JOIN period r ON r.source_type='VOID' AND r.source_id=p.id
      WHERE p.status='VOIDED' AND r.status='POSTED' AND NOT EXISTS (
        SELECT FROM %.journal_entry_lines l WHERE l.journal_entry_id IN(p.id,r.id)
        GROUP BY l.account_id,l.currency HAVING SUM(l.base_debit-l.base_credit)<>0 OR SUM(l.debit_amount-l.credit_amount)<>0)
    )
    SELECT j.id::text,j.entry_number,j.entry_date::text,COALESCE(j.source_type,''),COALESCE(j.source_id::text,''),
      l.id::text,a.code,COALESCE(t.code,''),COALESCE(t.kind,''),l.currency,l.base_debit,l.base_credit,
      a.account_type,COALESCE(orig.source_type,j.source_type,''),COALESCE(i.invoice_type,''),
      CASE COALESCE(orig.source_type,j.source_type,'')
        WHEN 'INVOICE' THEN COALESCE(i.journal_entry_id=COALESCE(orig.id,j.id),false)
        WHEN 'BANK_TRANSACTION' THEN b.id IS NOT NULL AND COALESCE(b.journal_entry_id=COALESCE(orig.id,j.id) OR COALESCE(orig.status,j.status)='VOIDED',false)
        ELSE false END,
      EXISTS(SELECT FROM pairs WHERE j.id IN(original,reversal)),
      EXISTS(SELECT FROM %.invoice_lines il WHERE il.invoice_id=i.id AND il.line_tax<>0 AND il.itc_percent IS NULL),COALESCE(m.digest,''),COALESCE(st.journal_digest,''),COALESCE(st.bank_id,'')
    FROM period j JOIN %.journal_entry_lines l ON l.journal_entry_id=j.id AND l.tenant_id=j.tenant_id
    JOIN %.accounts a ON a.id=l.account_id AND a.tenant_id=j.tenant_id
    LEFT JOIN manual_candidates m ON m.id=j.id
    LEFT JOIN settlement_candidates st ON st.id=j.id
    LEFT JOIN %.journal_entries orig ON j.source_type='VOID' AND orig.id=j.source_id AND orig.tenant_id=j.tenant_id
    LEFT JOIN %.tax_codes t ON t.id=l.tax_code_id AND t.tenant_id=j.tenant_id
    LEFT JOIN %.invoices i ON COALESCE(orig.source_type,j.source_type)='INVOICE' AND i.id=COALESCE(orig.source_id,j.source_id) AND i.tenant_id=j.tenant_id
    LEFT JOIN %.bank_transactions b ON COALESCE(orig.source_type,j.source_type)='BANK_TRANSACTION' AND b.id=COALESCE(orig.source_id,j.source_id) AND b.tenant_id=j.tenant_id
    UNION ALL
    SELECT '',i.invoice_number,i.issue_date::text,'UNPOSTED_INVOICE',i.id::text,'','','','','',0,0,'','','',false,false,false,'','',''
    FROM %.invoices i WHERE i.tenant_id=@tenant AND i.issue_date BETWEEN @start AND @end
      AND i.status NOT IN ('DRAFT','VOIDED') AND i.journal_entry_id IS NULL AND i.total<>0
    UNION ALL
    SELECT '',COALESCE(NULLIF(t.external_id,''),t.id::text),t.transaction_date::text,'UNRESOLVED_BANK',t.id::text,
        '',t.bank_account_id::text,'','',t.currency,GREATEST(t.amount,0),GREATEST(-t.amount,0),'','','',false,false,false,'','',''
    FROM %.bank_transactions t WHERE t.tenant_id=@tenant AND t.transaction_date <= @end
      AND NOT (COALESCE(t.match_status,'')='EXCLUDED' AND t.reviewed_by IS NOT NULL AND t.reviewed_at IS NOT NULL AND btrim(COALESCE(t.review_note,''))<>'')
      AND NOT EXISTS (SELECT FROM %.journal_entries p WHERE p.tenant_id=t.tenant_id AND p.status='POSTED' AND p.entry_date <= @end
        AND EXISTS(SELECT FROM %.journal_entry_lines pl JOIN %.bank_accounts ba ON ba.gl_account_id=pl.account_id AND ba.tenant_id=pl.tenant_id
          WHERE ba.id=t.bank_account_id AND pl.journal_entry_id=p.id AND pl.currency=t.currency AND pl.debit_amount-pl.credit_amount=t.amount)
        AND ((p.id=t.journal_entry_id AND p.source_type='BANK_TRANSACTION' AND p.source_id=t.id)
          OR EXISTS(SELECT FROM %.bank_journal_matches jm JOIN %.journal_entry_lines jl
              ON jl.id=jm.journal_line_id AND jl.tenant_id=jm.tenant_id
              JOIN %.bank_accounts ba ON ba.id=t.bank_account_id AND ba.tenant_id=jm.tenant_id AND ba.gl_account_id=jl.account_id
              WHERE jm.transaction_id=t.id AND jm.tenant_id=t.tenant_id AND jm.removed_at IS NULL
                AND t.journal_entry_id=p.id AND jl.journal_entry_id=p.id AND jl.currency=t.currency AND jl.debit_amount-jl.credit_amount=t.amount)
          OR EXISTS(SELECT FROM %.payments py WHERE py.tenant_id=t.tenant_id AND py.id=t.matched_payment_id
            AND py.journal_entry_id=p.id AND p.source_type='PAYMENT' AND p.source_id=py.id AND py.reversed_by_payment_id IS NULL)))
      AND NOT EXISTS(SELECT FROM %.bank_transfer_matches tr JOIN %.bank_transactions cp ON cp.id=CASE
        WHEN tr.transaction_id=t.id THEN tr.counterparty_transaction_id ELSE tr.transaction_id END
        AND cp.tenant_id=t.tenant_id AND cp.bank_account_id<>t.bank_account_id AND cp.amount=-t.amount AND cp.currency=t.currency
        WHERE tr.tenant_id=t.tenant_id AND t.id IN(tr.transaction_id,tr.counterparty_transaction_id))
      AND NOT EXISTS(SELECT FROM (
        SELECT DISTINCT ON(period_start,period_end) snapshot FROM %.hst_workpapers
        WHERE tenant_id=@tenant AND period_end<@start AND reviewed_at IS NOT NULL ORDER BY period_start,period_end,version DESC) history
        CROSS JOIN LATERAL jsonb_array_elements(snapshot->'sources') src
        JOIN LATERAL jsonb_array_elements(snapshot->'settlement_reviews') rev ON rev->>'journal_entry_id'=src->>'journal_entry_id'
        WHERE src->>'settlement_bank_transaction_id'=t.id::text AND rev->>'source_digest'=src->>'settlement_review_digest'
          AND src->>'entry_date'=t.transaction_date::text AND (src->>'debit')::numeric-(src->>'credit')::numeric=t.amount
          AND EXISTS(SELECT FROM %.journal_entries j WHERE j.tenant_id=t.tenant_id AND j.id::text=src->>'journal_entry_id' AND j.status='POSTED')
          AND EXISTS (SELECT FROM %.bank_accounts ba JOIN %.accounts a ON a.id=ba.gl_account_id
                  WHERE ba.id=t.bank_account_id AND ba.tenant_id=t.tenant_id AND a.code=src->>'account_code'))
    ORDER BY 3,1,6,5
