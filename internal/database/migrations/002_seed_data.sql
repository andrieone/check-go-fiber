-- Initial data so the app can be tested right after setup.
-- Runs once: the migrator records it in schema_migrations.
INSERT INTO users (name, email) VALUES
    ('Budi Santoso', 'budi@example.com'),
    ('Siti Rahayu',  'siti@example.com')
ON CONFLICT (email) DO NOTHING;

INSERT INTO products (name, price, stock) VALUES
    ('Kopi Bali Kintamani 250g', 85000, 10),
    ('Teh Hijau Organik 100g',   45000, 25),
    ('Madu Hutan 500ml',        120000,  5),
    ('Gula Aren Cair 350ml',     38000, 15),
    ('Kacang Mete Panggang 200g', 65000,  2);
