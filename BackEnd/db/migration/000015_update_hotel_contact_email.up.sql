-- 000015_update_hotel_contact_email.up.sql
-- Update default placeholder hotel contact email to production support address.

UPDATE hotel_settings
SET email = 'support@grandsaigonhotels.store',
    updated_at = now()
WHERE id = true
  AND email IN ('contact@hotel.local', 'contact@grandnavy.vn');
