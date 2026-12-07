# ADR-011: Firm document templates

**Status:** Proposed
**Date:** 2026-12-04
**Related:** [ADR-004](adr-004-practice-core.md), [ADR-005](adr-005-module-contract.md), [ADR-009](adr-009-practice-navigation.md), #264
**Tracking:** #278 (matter documents), #313 (invoice templates)

## Context

Firms draft the same documents repeatedly: engagement letters, retainers, demand letters and covering letters. Their
precedents already exist as Word files, and the documents they send out stay in Word. Lawyers edit the drafts, use track
changes, and exchange `.docx` with clients and opposing counsel.

Linchpin has no document templates today. The only templates in the code are email, journal entry and
chart-of-accounts templates. The data a precedent needs already exists:

- `contacts` holds the client: name, code, email, phone and address.
- `matters` holds the matter: name, `reference`, `responsible_lawyer_id` and `next_key_date`.
- `TenantSettings` holds the firm: name, address, email and phone.
- `users` holds each user's name and email.

Workspace Files (`internal/documents/workspace_files.go`, migration 094) stores files for a matter, task or invoice
through the `documents.Store` interface. It enforces matter access, including restricted matters.

The API image no longer ships Bun: the chat task server it ran moved out of core with the assistant (ADR-012). This engine would add Bun back.

## Decision

Firms author templates in Word. Linchpin fills them with matter data and saves the result to the matter's Files as an
editable `.docx`. It can also save a PDF copy.

### Authoring

A template is an ordinary `.docx` containing tags:

- `{client.name}` inserts a value.
- `{#client.address_line2}…{/client.address_line2}` shows a section only when the field has a value.
- `{^client.email}…{/client.email}` shows a section only when the field is blank.

Loops (`{#collection}…{/collection}`) belong to the engine, but v1 offers no collections. The first ones will be fee
rows in the Finance phase.

The tag names form the **field dictionary**. The dictionary is a public contract: firms write documents against it.
Names are only added in v1. Renaming or removing one needs a deprecation that keeps the old name working.

### Field dictionary v1 (practice fields only)

| Group | Fields |
|---|---|
| `firm` | `name`, `address`, `email`, `phone` |
| `client` | `name`, `code`, `email`, `phone`, `address_line1`, `address_line2`, `city`, `postal_code`, `country_code` |
| `matter` | `name`, `reference`, `next_key_date` |
| `lawyer` (responsible lawyer) | `name`, `email` |
| `author` (the user generating) | `name`, `email` |
| `date` | `today` (long form, en-CA, e.g. "December 4, 2026"), `today_iso` |

The dictionary has no `matter.number`. The firm's matter number is `matter.reference`.

Dates are formatted in Go before rendering, so templates need no expression language in v1.

Finance fields, such as fee rows, rates, totals and trust balances, come in a later phase. They will appear only where
Finance is installed and readable for the user, as the [ADR-004](adr-004-practice-core.md) boundary requires.

### Template library

Templates are firm-wide. They are not matter files, because Files has no firm-level scope.

Two new tenant-schema tables hold them:

- `document_templates`: `id`, `tenant_id`, `name`, `description`, `status` (`active` or `retired`),
  `current_version_id`, and created and updated metadata.
- `document_template_versions`: `id`, `template_id`, `version`, `storage_key`, `sha256`, `size`, `tags` (jsonb),
  `uploaded_by` and `uploaded_at`.

Template bytes go through the existing `documents.Store`. Replacing a template adds a version and never overwrites the
old one. Retiring a template hides it from the picker. Every version is kept, so a generated document can always be
traced to the exact template that produced it.

**Who manages templates:** tenant owners and admins upload, replace and retire them. Every member who can add a file to
a matter can generate from an active template.

### Validation on upload

At upload, Linchpin parses the template and extracts every tag with docxtemplater's inspect module. It checks each tag
against the field dictionary. The upload is rejected with a per-tag report when the template has:

- an unknown tag, with the closest valid name suggested (for example `client.nmae` → `client.name`);
- a malformed or unclosed tag;
- a section or loop whose name is not a field or collection in the dictionary.

The accepted tag list is stored on the version. The UI shows it, so the author can see what the template will fill.

### Generation

From a matter, the user picks a template, and optionally ticks **Also save as PDF**. The API then:

1. Checks matter access with the same rules as Files, including restricted matters.
2. Builds the field data server-side from the matter, its client, its responsible lawyer, the firm and the author. The
   client never supplies field values.
3. Renders the `.docx` and saves it to the matter's Files as
   `<template name> – <matter name> – <YYYY-MM-DD>.docx`. Each generation creates a new file; none is overwritten.
4. If PDF was requested, converts that `.docx` and saves the PDF next to it.
5. Records a tenant audit event naming the template version, the matter and the user.

A field with no value renders as empty. The response lists the blank fields, so the UI can say "3 fields were blank:
client phone, …".

### Engine: docxtemplater on Bun

The Go API stays the owner of authorization, data assembly, storage and audit. Rendering is a small Bun entry point,
bundled into the image with `bun build`, as the retired chat task server was. Go runs it with `exec.CommandContext` and passes the template bytes and
the field JSON on stdin. Bun returns the `.docx` or the tag report on stdout. Each run has a timeout and output-size
cap.

We chose docxtemplater (MIT) with pizzip (MIT OR GPL-3.0, used under MIT) because Word often splits a tag across
several XML text runs. docxtemplater reassembles those runs, and the Go `.docx` libraries we checked do not do this
reliably. Loops and conditions are in its open-source core. We will not use its paid modules (images, HTML insertion).

### PDF: Gotenberg

Gotenberg (MIT) converts `.docx` to PDF through LibreOffice. It ships as a service in both the development
`docker-compose.yml` and `deploy/selfhost/docker-compose.yml`. The API reaches it at `GOTENBERG_URL`.

- Gotenberg runs on the internal compose network only. It publishes no port and has no outbound internet access, so
  client documents stay in the installation.
- Without `GOTENBERG_URL`, for example on a minimal install, the API reports that PDF is unavailable. The UI then hides
  the option and `.docx` generation still works.
- The image is about 1 GB. The self-hosting guide states this and explains how to leave Gotenberg out.

### Limits and safety

Templates are uploaded files, and v1 treats them as untrusted input. The **Limits** in the tracking issue are the
starting values:

- Only `.docx` is accepted. `.docm`, `.doc` and `.dotx` are rejected.
- Uploads are capped at 10 MB. The unzipped size is capped at 50 MB, and the number of zip entries is limited.
- XML is parsed without resolving external entities.
- Rendering runs with a 20 s timeout and PDF conversion with a 60 s timeout.
- Generated documents inherit the matter's access rules, because they are ordinary matter files.

### Not in v1

- Finance fields and loops on matter documents, such as `{#fees}`, rates and totals. Invoice templates are the
  exception, covered under *Invoice templates* above.
- An in-app template editor. A rich-text editor fits short templates later, but not long precedents.
- Starter templates. Precedent content, such as an Ontario engagement letter, needs a lawyer's review before it ships.
- Images in templates beyond the firm's own letterhead, which lives in the Word file.
- Bulk generation across matters, and e-signature, which is a plugin under [ADR-004](adr-004-practice-core.md).

### Invoice templates (Finance phase, #313)

This section brings the Finance phase forward for one document: the invoice PDF. Matter templates above are
unchanged.

**Kind.** `document_templates` gains `kind` (`matter_document` or `invoice`, default `matter_document`). The matter
picker lists only `matter_document`. Uploading, replacing or retiring an `invoice` template requires owner or admin
**and** Finance write access. Practice-only builds (`-tags practice`) expose no invoice-template routes or UI.

**One active invoice template per tenant.** Activating a new one replaces the previous active template. Credit notes
use the same template with `{#invoice.is_credit_note}…{/invoice.is_credit_note}` sections.

**Invoice field dictionary.** `firm.*` and `client.*` are as above. `client.*` comes from the invoice's contact.
`matter.name` and `matter.reference` are empty when the invoice has no matter.

| Group | Fields |
|---|---|
| `invoice` | `number`, `type`, `status`, `issue_date`, `due_date`, `reference`, `currency`, `notes`, `is_credit_note` |
| `lines` (loop) | `number`, `description`, `quantity`, `unit`, `unit_price`, `discount`, `tax_rate`, `tax_code`, `subtotal`, `tax`, `total` |
| `totals` | `subtotal`, `tax`, `total`, `amount_paid`, `balance_due` |
| `tax_summary` (loop) | `code`, `rate`, `base`, `tax`, one row per tax code (rate when no code) |
| `payment` | `terms`, `bank_details` (from tenant PDF settings) |

Money is formatted in Go in en-CA style with the currency code. Rates are percentages. Dates follow the `date` rules
above. **All amounts come from the stored invoice and its lines. Templates never compute totals.** `balance_due` is
`total − amount_paid`.

**Rendering.** All invoice PDF paths call one selector, `pdf.Service.RenderInvoice`. These are the download route,
email with attachment, and recurring email. The CLI uses the download route. With an active invoice template and
Gotenberg available, the selector fills the template and converts it to PDF. Otherwise it uses the built-in Maroto
layout. Every render reports its source (`builtin` or a template version ID).

**Failure policy.** A template exists but rendering or conversion fails:

- *Download or manual email:* the request fails with an error naming the template. Linchpin never silently sends a
  layout the user did not choose.
- *Recurring run:* falls back to the built-in layout so scheduled billing continues. The fallback is recorded in the
  run result and the tenant audit log.

**Audit.** Each email that attaches an invoice PDF records a tenant audit event with the invoice, the render source and
the actor (none for recurring runs).

**Not in this phase:** quote templates, multiple active invoice templates, fee rows on matter documents, and trust
fields.

## Consequences

- Templates are a practice-core feature, so they work in practice-only installs. Finance fields come later.
- The field dictionary becomes a versioned contract, like the plugin runtime headers. It needs a firm-facing reference,
  `docs/DOCUMENT_TEMPLATES.md`, with an example template.
- The image gains a second Bun entry point but no new runtime. The standard compose files gain a Gotenberg service.
- Gotenberg also renders HTML to PDF. Invoice PDFs could later move off maroto through it, but that would need its own
  decision.
- The CLI gets template list, upload and generate commands, following the existing CLI parity convention.

## Alternatives considered

| Option | Why it was not chosen |
|---|---|
| In-app rich-text editor as the primary authoring tool | It handles numbering, letterhead and long precedents poorly, and exporting to `.docx` loses formatting. It is kept as a later option for short templates. |
| HTML templates rendered to PDF | Firms cannot easily edit HTML, and the output is not an editable Word file. |
| Typst | Firm staff would have to learn a markup language. |
| A Go `.docx` library | Tags split across XML runs break placeholder replacement. |
| Carbone | Its community licence is not OSI-approved. |
| A hosted document-generation API | Client documents would leave the firm's installation. |

## Success measure

A firm uploads its own engagement letter, fixes any tag errors that upload reports, and generates a correctly filled
`.docx` and PDF on a real matter in under a minute. It makes no changes to the Word layout.
