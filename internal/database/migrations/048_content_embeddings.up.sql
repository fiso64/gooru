-- What a picture shows, for smart search. A vector of NULL marks content that
-- could not be read, so it is not tried again and again.
CREATE TABLE content_embeddings (
    -- Grows with every write, so that a reader can ask for what is new.
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    content_hash TEXT NOT NULL UNIQUE,
    model TEXT NOT NULL,
    vector BLOB,
    FOREIGN KEY (content_hash) REFERENCES contents(hash) ON DELETE CASCADE
);
