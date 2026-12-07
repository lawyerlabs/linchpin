
-- Demo User (password: demo12345)
INSERT INTO users (id, email, password_hash, name, is_active)
VALUES (
    'a0000000-0000-0000-0000-000000000001'::uuid,
    'demo@example.com',
    '$2a$10$NDz5VvAjksvnHzAq1p892.rZedeCGsy08iEiYzMUWcudFe7XH08pi',
    'Demo User',
    true
) ON CONFLICT (email) DO NOTHING;

-- Demo Tenant
INSERT INTO tenants (id, name, slug, schema_name, settings, is_active)
VALUES (
    'b0000000-0000-0000-0000-000000000001'::uuid,
    'Acme Corporation',
    'acme',
    'tenant_acme',
    '{
        "country_code": "CA",
        "timezone": "America/Toronto",
        "date_format": "YYYY-MM-DD",
        "reg_code": "123456789",
        "address": "100 King Street West, Suite 500, Toronto, ON M5X 1A9",
        "email": "info@acme.example.com",
        "phone": "+1 416-555-0100"
    }'::jsonb,
    true
) ON CONFLICT (slug) DO NOTHING;

-- Mark onboarding as complete (column added in migration 009, safe to fail if column missing)
DO $$ BEGIN
    UPDATE tenants SET onboarding_completed = true WHERE id = 'b0000000-0000-0000-0000-000000000001'::uuid;
EXCEPTION WHEN undefined_column THEN
    NULL;
END $$;

-- Link demo user to tenant
INSERT INTO tenant_users (tenant_id, user_id, role, is_default)
VALUES (
    'b0000000-0000-0000-0000-000000000001'::uuid,
    'a0000000-0000-0000-0000-000000000001'::uuid,
    'admin',
    true
) ON CONFLICT (tenant_id, user_id) DO NOTHING;

-- Demo Plugin (instance-enabled, tenant-disabled by default)
INSERT INTO plugins (
    id,
    name,
    display_name,
    description,
    version,
    repository_url,
    repository_type,
    author,
    license,
    homepage_url,
    state,
    granted_permissions,
    manifest,
    installed_at,
    updated_at
) VALUES (
    '66000000-0000-0000-0001-000000000001'::uuid,
    'demo-contacts-sync',
    'Demo Contacts Sync',
    'Demo plugin for tenant-level plugin management workflows',
    '1.0.0',
    'https://github.com/lawyerlabs/linchpin-demo-contacts-sync',
    'github',
    'HMB Research',
    'MIT',
    'https://github.com/lawyerlabs/linchpin',
    'enabled',
    ARRAY['storage:read']::text[],
    '{
        "name": "demo-contacts-sync",
        "display_name": "Demo Contacts Sync",
        "version": "1.0.0",
        "description": "Demo plugin for tenant-level plugin management workflows",
        "author": "HMB Research",
        "license": "MIT",
        "homepage": "https://github.com/lawyerlabs/linchpin",
        "permissions": ["storage:read"]
    }'::jsonb,
    now(),
    now()
) ON CONFLICT (name) DO UPDATE SET
    display_name = EXCLUDED.display_name,
    description = EXCLUDED.description,
    version = EXCLUDED.version,
    repository_url = EXCLUDED.repository_url,
    repository_type = EXCLUDED.repository_type,
    author = EXCLUDED.author,
    license = EXCLUDED.license,
    homepage_url = EXCLUDED.homepage_url,
    state = EXCLUDED.state,
    granted_permissions = EXCLUDED.granted_permissions,
    manifest = EXCLUDED.manifest,
    updated_at = now();

-- Create the tenant schema
SELECT create_tenant_schema('tenant_acme');

-- Contacts (7 total: 4 clients, 3 suppliers). All fictional Ontario businesses.
INSERT INTO tenant_acme.contacts (id, tenant_id, code, name, contact_type, reg_code, email, phone, address_line1, city, postal_code, country_code) VALUES
-- Customers
('d0000000-0000-0000-0001-000000000001'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'C001', 'Lakeshore Legal LLP', 'CUSTOMER', '100000001', 'accounts@lakeshore-legal.example.com', '+1 416-555-0111', '200 Bay Street, Suite 1200', 'Toronto', 'M5J 2J1', 'CA'),
('d0000000-0000-0000-0001-000000000002'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'C002', 'Rideau Consulting Inc.', 'CUSTOMER', '100000002', 'billing@rideau-consulting.example.com', '+1 613-555-0122', '50 OConnor Street, Suite 300', 'Ottawa', 'K1P 6L2', 'CA'),
('d0000000-0000-0000-0001-000000000003'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'C003', 'Harbourfront Advisory', 'CUSTOMER', '100000003', 'finance@harbourfront-advisory.example.com', '+1 416-555-0133', '10 Queens Quay West', 'Toronto', 'M5J 2R9', 'CA'),
('d0000000-0000-0000-0001-000000000004'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'C004', 'Greenbelt Engineering Ltd.', 'CUSTOMER', '100000004', 'ap@greenbelt-engineering.example.com', '+1 905-555-0144', '1 James Street North', 'Hamilton', 'L8R 2K3', 'CA'),
-- Suppliers
('d0000000-0000-0000-0002-000000000001'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'S001', 'Office Supplies Ltd', 'SUPPLIER', '100000005', 'orders@officesupplies.example.com', '+1 416-555-0155', '55 Spadina Avenue', 'Toronto', 'M5V 2J2', 'CA'),
('d0000000-0000-0000-0002-000000000002'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'S002', 'CloudHost Services', 'SUPPLIER', '100000006', 'billing@cloudhost.example.com', '+1 519-555-0166', '150 King Street South', 'Waterloo', 'N2J 1P8', 'CA'),
('d0000000-0000-0000-0002-000000000003'::uuid, 'b0000000-0000-0000-0000-000000000001'::uuid, 'S003', 'Northern Marketing Agency Inc.', 'SUPPLIER', '100000007', 'invoices@northern-marketing.example.com', '+1 416-555-0177', '401 Richmond Street West', 'Toronto', 'M5V 3A8', 'CA')
ON CONFLICT DO NOTHING;

-- Practice management demo data. IDs are stable because reset recreates tenant schema.
-- Matter practice_area codes must be listed in tenant settings (see matter_workspace.go).
UPDATE public.tenants SET settings = settings || '{"practice_areas": [{"code": "10", "name": "Corporate & Commercial"}, {"code": "20", "name": "Dispute Resolution"}, {"code": "70", "name": "Real Estate"}]}'::jsonb
WHERE id = 'b0000000-0000-0000-0000-000000000001'::uuid;

INSERT INTO tenant_acme.task_boards (id, tenant_id, name) VALUES
('e0000000-0000-0000-0001-000000000001', 'b0000000-0000-0000-0000-000000000001', 'Corporate'),
('e0000000-0000-0000-0001-000000000002', 'b0000000-0000-0000-0000-000000000001', 'Litigation')
ON CONFLICT DO NOTHING;

INSERT INTO tenant_acme.task_columns (id, tenant_id, board_id, name, "position", completed) VALUES
('e0000000-0000-0000-0002-000000000001', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Intake & Conflicts', 0, false),
('e0000000-0000-0000-0002-000000000002', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Articles & Filings', 1, false),
('e0000000-0000-0000-0002-000000000003', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Minute Book', 2, false),
('e0000000-0000-0000-0002-000000000004', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Closing & Billing', 3, false),
('e0000000-0000-0000-0002-000000000005', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Complete', 4, true),
('e0000000-0000-0000-0002-000000000006', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Intake', 0, false),
('e0000000-0000-0000-0002-000000000007', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Pleadings', 1, false),
('e0000000-0000-0000-0002-000000000008', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Discovery', 2, false),
('e0000000-0000-0000-0002-000000000009', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Mediation', 3, false),
('e0000000-0000-0000-0002-000000000010', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Complete', 4, true)
ON CONFLICT DO NOTHING;

INSERT INTO tenant_acme.task_templates (id, tenant_id, board_id, name) VALUES
('e0000000-0000-0000-0003-000000000001', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Standard OBCA Package'),
('e0000000-0000-0000-0003-000000000002', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'Federal Subsidiary Package'),
('e0000000-0000-0000-0003-000000000003', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Civil Claim Package'),
('e0000000-0000-0000-0003-000000000004', 'b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'Discovery & Mediation')
ON CONFLICT DO NOTHING;
INSERT INTO tenant_acme.task_template_items (tenant_id, board_id, template_id, "position", column_id, title, description) VALUES
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'e0000000-0000-0000-0003-000000000001', 0, 'e0000000-0000-0000-0002-000000000001', 'Initial conflict check', 'Confirm client and related-party conflicts.'),
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'e0000000-0000-0000-0003-000000000001', 1, 'e0000000-0000-0000-0002-000000000002', 'File Ontario Articles of Incorporation', 'Prepare and file articles with the Ontario Business Registry.'),
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000001', 'e0000000-0000-0000-0003-000000000002', 0, 'e0000000-0000-0000-0002-000000000003', 'Prepare organizational resolutions', 'Draft initial resolutions and minute book.'),
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'e0000000-0000-0000-0003-000000000003', 0, 'e0000000-0000-0000-0002-000000000006', 'Review pleadings and limitation dates', 'Confirm claim particulars and applicable deadlines.'),
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'e0000000-0000-0000-0003-000000000003', 1, 'e0000000-0000-0000-0002-000000000007', 'Prepare statement of claim', 'Draft and serve originating process.'),
('b0000000-0000-0000-0000-000000000001', 'e0000000-0000-0000-0001-000000000002', 'e0000000-0000-0000-0003-000000000004', 0, 'e0000000-0000-0000-0002-000000000008', 'Prepare document discovery plan', 'Identify custodians and relevant records.')
ON CONFLICT DO NOTHING;

INSERT INTO tenant_acme.matters (id, tenant_id, contact_id, name, responsible_lawyer_id, next_key_date, practice_area, tags) VALUES
('f0000000-0000-0000-0001-000000000001', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000001', 'Ontario Incorporation - Lakeshore', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 5, '10', ARRAY['corporate','incorporation']),
('f0000000-0000-0000-0001-000000000002', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000001', 'Commercial Lease Review - Lakeshore', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 12, '70', ARRAY['commercial','lease']),
('f0000000-0000-0000-0001-000000000003', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000002', 'Share Purchase - Rideau', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 21, '10', ARRAY['corporate','transaction']),
('f0000000-0000-0000-0001-000000000004', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000003', 'Shareholder Dispute - Harbourfront', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 3, '20', ARRAY['litigation','shareholder']),
('f0000000-0000-0000-0001-000000000005', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000003', 'Debt Recovery - Harbourfront', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 30, '20', ARRAY['litigation','collections']),
('f0000000-0000-0000-0001-000000000006', 'b0000000-0000-0000-0000-000000000001', 'd0000000-0000-0000-0001-000000000004', 'Engineering Services Agreement - Greenbelt', 'a0000000-0000-0000-0000-000000000001', CURRENT_DATE + 10, '70', ARRAY['commercial','contracts'])
ON CONFLICT DO NOTHING;

INSERT INTO tenant_acme.matter_tasks (id, tenant_id, contact_id, matter_id, board_id, column_id, title, description, assignee_user_id, due_date, created_by, high_priority) VALUES
('f0000000-0000-0000-0002-000000000001','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000001','f0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000001','Collect initial retainer and ID check','Obtain signed engagement and complete client identification.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE - 2,'a0000000-0000-0000-0000-000000000001',true),
('f0000000-0000-0000-0002-000000000002','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000001','f0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000002','Clear corporate name NUANS search','Confirm proposed corporate name availability.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000003','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000001','f0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000003','Prepare organizational resolutions','Draft director and shareholder resolutions.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 4,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000004','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000001','f0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000001','Review lease and permitted use','Review renewal, assignment and permitted-use provisions.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 1,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000005','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000002','f0000000-0000-0000-0001-000000000003','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000002','Draft share purchase agreement','Prepare first draft for client review.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 6,'a0000000-0000-0000-0000-000000000001',true),
('f0000000-0000-0000-0002-000000000006','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000002','f0000000-0000-0000-0001-000000000003','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000003','Prepare closing checklist','Confirm closing deliverables and signing authorities.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 9,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000007','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000004','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000006','Confirm parties and conflict search','Verify related parties and complete conflict review.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE - 1,'a0000000-0000-0000-0000-000000000001',true),
('f0000000-0000-0000-0002-000000000008','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000004','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000007','Draft statement of claim','Set out material facts and relief sought.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 2,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000009','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000004','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000008','Collect key correspondence','Request relevant documents from client.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 7,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000010','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000005','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000006','Send demand letter','Prepare concise demand and supporting calculation.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000011','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000005','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000007','Prepare motion record','Assemble affidavit and supporting materials.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 5,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000012','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000004','f0000000-0000-0000-0001-000000000006','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000001','Review services scope and fees','Confirm deliverables, liability cap and payment terms.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE - 3,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000013','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000004','f0000000-0000-0000-0001-000000000006','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000002','Redline indemnity provisions','Propose balanced indemnity and insurance wording.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 3,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000014','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000001','f0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000004','Issue closing report','Send executed documents and closing summary.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 14,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000015','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000002','f0000000-0000-0000-0001-000000000003','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000004','Confirm funds flow','Verify payment instructions and closing funds.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 11,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000016','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000004','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000009','Prepare mediation brief','Summarize issues, evidence and settlement position.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 15,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000017','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000003','f0000000-0000-0000-0001-000000000005','e0000000-0000-0000-0001-000000000002','e0000000-0000-0000-0002-000000000008','Review debtor financial records','Assess recovery options and enforcement risks.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 8,'a0000000-0000-0000-0000-000000000001',false),
('f0000000-0000-0000-0002-000000000018','b0000000-0000-0000-0000-000000000001','d0000000-0000-0000-0001-000000000004','f0000000-0000-0000-0001-000000000006','e0000000-0000-0000-0001-000000000001','e0000000-0000-0000-0002-000000000003','Prepare execution version','Incorporate agreed changes and prepare signature copy.','a0000000-0000-0000-0000-000000000001',CURRENT_DATE + 6,'a0000000-0000-0000-0000-000000000001',false)
ON CONFLICT DO NOTHING;
