CREATE TABLE session_content_marks (
    session_id TEXT NOT NULL PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    rule TEXT NOT NULL
);

CREATE TABLE session_result_urls (
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    digest TEXT NOT NULL CHECK (length(digest) = 64),
    PRIMARY KEY (session_id, digest)
);
