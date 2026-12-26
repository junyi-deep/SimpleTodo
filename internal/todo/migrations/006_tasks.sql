-- One row per logical task, shared across projected days. No binary data in list queries.
CREATE TABLE task_details(
 logical_id TEXT PRIMARY KEY NOT NULL, description TEXT NOT NULL DEFAULT '',
 estimate_minutes INTEGER NOT NULL DEFAULT 0 CHECK(estimate_minutes BETWEEN 0 AND 525600),
 waiting_for TEXT NOT NULL DEFAULT '', follow_up TEXT NOT NULL DEFAULT '',
 source_url TEXT NOT NULL DEFAULT '', version INTEGER NOT NULL DEFAULT 1, updated_at INTEGER NOT NULL
);
CREATE TABLE task_files(
 id TEXT PRIMARY KEY,logical_id TEXT NOT NULL REFERENCES task_details(logical_id) ON DELETE CASCADE,
 name TEXT NOT NULL, media_type TEXT NOT NULL, bytes INTEGER NOT NULL, created_at INTEGER NOT NULL,
 digest TEXT NOT NULL REFERENCES file_content(digest), UNIQUE(logical_id,digest)
);
CREATE INDEX idx_task_files_digest ON task_files(digest);
CREATE TABLE file_content(digest TEXT PRIMARY KEY, content BLOB NOT NULL);
CREATE TRIGGER release_file_content AFTER DELETE ON task_files
BEGIN
 DELETE FROM file_content WHERE digest=OLD.digest AND NOT EXISTS(SELECT 1 FROM task_files WHERE digest=OLD.digest);
END;
CREATE TABLE task_day_priorities(day TEXT NOT NULL,logical_id TEXT NOT NULL,position INTEGER NOT NULL,
 PRIMARY KEY(day,logical_id), UNIQUE(day,position));
CREATE TABLE task_plan_history(id INTEGER PRIMARY KEY,logical_id TEXT NOT NULL,action TEXT NOT NULL,
 previous_end INTEGER, current_end INTEGER,changed_at INTEGER NOT NULL);
CREATE INDEX idx_task_plan_hist ON task_plan_history(logical_id,id);
CREATE TABLE task_collections(id TEXT PRIMARY KEY,kind TEXT NOT NULL,title TEXT NOT NULL,data_json TEXT NOT NULL,updated_at INTEGER NOT NULL);
CREATE INDEX idx_collections_kind ON task_collections(kind,updated_at DESC);
CREATE TABLE task_changes(id INTEGER PRIMARY KEY,op TEXT NOT NULL,created_at INTEGER NOT NULL,
 revision TEXT NOT NULL, snapshot_json TEXT NOT NULL, restored INTEGER NOT NULL DEFAULT 0);
CREATE TABLE task_trash(id TEXT PRIMARY KEY,change_id INTEGER NOT NULL REFERENCES task_changes(id) ON DELETE CASCADE,
 title TEXT NOT NULL, parent_id TEXT, removed_at INTEGER NOT NULL, branch_json TEXT NOT NULL);
CREATE INDEX idx_trash_removed ON task_trash(removed_at DESC);
CREATE INDEX idx_trash_change ON task_trash(change_id);
CREATE INDEX idx_details_follow_up ON task_details(follow_up,logical_id) WHERE follow_up<>'';
