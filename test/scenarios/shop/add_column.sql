ALTER TABLE orders ADD COLUMN paid boolean;
UPDATE orders SET paid = (status = 'paid');
ALTER TABLE orders ALTER COLUMN paid SET NOT NULL;
