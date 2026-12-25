-- When a due recurring rule fails, the scheduler leaves it alone until retry_at
-- and carries on with the other rules. NULL means the last attempt succeeded or
-- the owner has edited the rule since. Additive: existing rules start as NULL.
ALTER TABLE recurring_transaction_rules
	ADD COLUMN retry_at timestamptz;
