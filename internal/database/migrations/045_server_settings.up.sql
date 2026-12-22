-- Server settings changed in the web interface, one JSON value per setting.
-- They live in the database so protected mode encrypts them with it.
CREATE TABLE server_settings (
    name TEXT PRIMARY KEY,
    value TEXT NOT NULL
) WITHOUT ROWID;
