-- Who performed each dispatch action, and where it came from.
-- user_name is the dispatcher or the driver. source is Dispatcher or Driver.

ALTER TABLE dispatch_log
    ADD COLUMN user_name VARCHAR(255),
    ADD COLUMN source VARCHAR(30);
