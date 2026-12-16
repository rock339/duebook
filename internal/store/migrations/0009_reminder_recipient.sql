-- P6: reminder email recipients are per user instead of one global address.

ALTER TABLE reminder_jobs ADD COLUMN recipient TEXT NOT NULL DEFAULT '';

UPDATE reminder_jobs SET recipient = COALESCE((
    SELECT u.email FROM ledgers l JOIN users u ON u.id = l.owner_user_id
    WHERE l.id = reminder_jobs.ledger_id
), '')
WHERE recipient = '';
