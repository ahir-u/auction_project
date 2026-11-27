BEGIN;

LOCK TABLE payments, orders IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM payments) OR EXISTS (SELECT 1 FROM orders WHERE status = 'paid') THEN
        RAISE EXCEPTION 'cannot roll back orders with payment history or unresolved attempts';
    END IF;
END;
$$;

DROP TABLE payments;
DROP FUNCTION validate_payment_update();
DROP TABLE orders;
DROP FUNCTION validate_order_write();

COMMIT;
