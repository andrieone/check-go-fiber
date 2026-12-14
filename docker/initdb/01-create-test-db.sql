-- Runs once, when the PostgreSQL container is created for the first time.
-- The app database (order_stock) is created by POSTGRES_DB; this adds a
-- separate database for the integration tests.
CREATE DATABASE order_stock_test;
