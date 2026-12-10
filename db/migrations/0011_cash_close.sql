-- Closing a shift and cash in/out (CORE-26, CORE-27): what the server needs for shift.close,
-- shift.note and cash.movement. Design: docs/specs/cash.md. shift.open and the 'conflict' status
-- came with 0008.
-- Not mirrored in docs/architecture/schema.sql (which stays equal to 0001 + 0002), like 0003 to 0010.

-- Closing needs a note when the variance is over the threshold and none was written (CORE-27 rule 3).
-- The shift closes anyway (the money is counted); the note comes later in shift.note.
alter table shifts add column note_required boolean not null default false;
-- What the cashier counted per denomination, as sent: {"100000": 10, "50000": 5}. Information only.
alter table shifts add column counted_detail jsonb;

-- The agreed default is Rp5.000 (the table said 10000). Only rows created from now on change.
alter table business_settings alter column cash_variance_note_threshold set default 5000;

-- Core/sync stores what it answered next to the receipt, so a device that lost the answer and
-- sends the mutation again gets the same extra fields (note_required, expected_cash, variance).
alter table sync_receipts add column answer jsonb;
