-- 000014_create_promotions.down.sql
ALTER TABLE payment_intents
    DROP COLUMN IF EXISTS failure_code,
    DROP COLUMN IF EXISTS promotion_application_id;
ALTER TABLE invoice_lines DROP COLUMN IF EXISTS discount_amount;
ALTER TABLE invoices DROP COLUMN IF EXISTS discount_amount;
ALTER TABLE bookings
    DROP COLUMN IF EXISTS discount_amount,
    DROP COLUMN IF EXISTS original_subtotal_amount;
DROP TABLE IF EXISTS promotion_applications;
DROP TABLE IF EXISTS promotion_codes;
