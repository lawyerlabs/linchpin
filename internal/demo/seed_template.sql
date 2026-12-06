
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
