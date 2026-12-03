-- Schema dumped from Dockery 9bb97d25967f, before system_settings existed.
CREATE TABLE audit_logs (
    id integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    ts datetime NOT NULL,
    actor text NOT NULL,
    action text NOT NULL,
    target text NULL,
    scope text NULL,
    client_ip text NULL,
    success bool NOT NULL DEFAULT (true),
    detail json NULL
);
CREATE INDEX auditlog_ts ON audit_logs (ts);
CREATE INDEX auditlog_actor ON audit_logs (actor);
CREATE INDEX auditlog_action ON audit_logs (action);

CREATE TABLE repo_meta (
    id integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    repo text NOT NULL,
    latest_tag text NULL,
    tag_count integer NOT NULL DEFAULT (0),
    size integer NOT NULL DEFAULT (0),
    created text NULL,
    platforms json NULL,
    pull_count integer NOT NULL DEFAULT (0),
    last_pulled_at datetime NULL,
    refreshed_at datetime NOT NULL
);
CREATE UNIQUE INDEX repo_meta_repo_key ON repo_meta (repo);
CREATE UNIQUE INDEX repometa_repo ON repo_meta (repo);
CREATE INDEX repometa_size ON repo_meta (size);
CREATE INDEX repometa_created ON repo_meta (created);
CREATE INDEX repometa_tag_count ON repo_meta (tag_count);
CREATE INDEX repometa_refreshed_at ON repo_meta (refreshed_at);

CREATE TABLE users (
    id integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    username text NOT NULL,
    password_hash text NOT NULL,
    role text NOT NULL DEFAULT ('view'),
    disabled bool NOT NULL DEFAULT (false),
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL
);
CREATE UNIQUE INDEX users_username_key ON users (username);
CREATE UNIQUE INDEX user_username ON users (username);

CREATE TABLE repo_permissions (
    id integer NOT NULL PRIMARY KEY AUTOINCREMENT,
    repo_pattern text NOT NULL,
    created_at datetime NOT NULL,
    user_permissions integer NOT NULL,
    CONSTRAINT repo_permissions_users_permissions
        FOREIGN KEY (user_permissions) REFERENCES users (id) ON DELETE NO ACTION
);
CREATE UNIQUE INDEX repopermission_repo_pattern_user_permissions
    ON repo_permissions (repo_pattern, user_permissions);

-- Both seeded accounts use the suite's test-only admin password.
INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
    (41, 'before-upgrade', '$2y$04$BLRR2PTwhCRAqVOQAOx5FeLFc2IyF48e4ooANyJ30YbP8Skf9ME1.', 'admin', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
    (42, 'legacy-reader', '$2y$04$BLRR2PTwhCRAqVOQAOx5FeLFc2IyF48e4ooANyJ30YbP8Skf9ME1.', 'view', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO repo_permissions (id, repo_pattern, created_at, user_permissions)
    VALUES (7, 'legacy/*', '2026-01-01T00:00:00Z', 42);
