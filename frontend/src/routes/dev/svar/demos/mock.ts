// Sample data for the dev-only /dev/svar page. Nothing here is persisted.

export const invoices = [
	{ id: 141, number: 'INV-2026-0141', client: 'Northwind Holdings', due: '2026-12-15', status: 'Sent', amount: '4250.00' },
	{ id: 140, number: 'INV-2026-0140', client: 'Acme Legal Services', due: '2026-11-30', status: 'Paid', amount: '1980.00' },
	{ id: 139, number: 'INV-2026-0139', client: 'Globex Ltd', due: '2026-11-10', status: 'Overdue', amount: '7600.00' },
	{ id: 138, number: 'INV-2026-0138', client: 'Initech Inc', due: '2026-12-20', status: 'Pending', amount: '320.00' },
	{ id: 137, number: 'INV-2026-0137', client: 'Umbrella Corp', due: '2026-12-31', status: 'Draft', amount: '12400.00' },
	{ id: 136, number: 'INV-2026-0136', client: 'Northwind Holdings', due: '2026-10-31', status: 'Paid', amount: '860.50' }
];

export const day = (d: number, h = 0, m = 0) => new Date(2026, 11, d, h, m);
