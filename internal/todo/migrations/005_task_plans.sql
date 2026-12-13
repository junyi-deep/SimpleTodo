ALTER TABLE tasks ADD COLUMN logical_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN planned_end INTEGER;
ALTER TABLE tasks ADD COLUMN extended_until INTEGER;
ALTER TABLE tasks ADD COLUMN follow_parent INTEGER NOT NULL DEFAULT 0 CHECK(follow_parent IN (0,1));
UPDATE tasks SET logical_id=coalesce(series_id,id),planned_end=ends_at;
CREATE INDEX idx_tasks_logical ON tasks(logical_id);
CREATE INDEX idx_tasks_series_day ON tasks(series_id,planned_date) WHERE parent_id IS NULL;
CREATE TABLE task_logical_expansion(logical_id TEXT PRIMARY KEY NOT NULL,expanded INTEGER NOT NULL CHECK(expanded IN (0,1)));
INSERT OR REPLACE INTO task_logical_expansion
SELECT t.logical_id,x.expanded FROM task_expansion x JOIN tasks t ON t.id=x.task_id ORDER BY t.planned_date,t.updated_at;
