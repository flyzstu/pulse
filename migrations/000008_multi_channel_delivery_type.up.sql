ALTER TABLE devices DROP CONSTRAINT IF EXISTS devices_delivery_type_check;
ALTER TABLE devices ALTER COLUMN delivery_type TYPE varchar(128);
