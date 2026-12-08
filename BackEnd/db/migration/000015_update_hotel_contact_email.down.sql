-- 000015_update_hotel_contact_email.down.sql

UPDATE hotel_settings
SET email = 'contact@hotel.local',
    updated_at = now()
WHERE id = true
  AND email = 'support@grandsaigonhotels.store';
