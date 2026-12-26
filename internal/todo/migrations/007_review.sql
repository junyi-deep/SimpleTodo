-- Keep notes' six-column layout compatible with existing desktop commands.
CREATE TABLE note_attributes(
    note_id TEXT PRIMARY KEY NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    pinned INTEGER NOT NULL DEFAULT 0,
    archived INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE note_tags(
    note_id TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    tag_id TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY(note_id,tag_id)
);
CREATE INDEX idx_note_tags_tag ON note_tags(tag_id,note_id);

CREATE TABLE note_drafts(
    draft_key TEXT PRIMARY KEY NOT NULL,
    draft_json TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE TABLE note_templates(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    title TEXT NOT NULL,
    content TEXT NOT NULL
);
INSERT INTO note_templates VALUES
('day','日报','{{日期}} 日报','## 今天做了什么

-' || char(32) || '

## 明日重点

- [ ] '),
('week','周记','{{日期}} 周记','## 本周成果

-' || char(32) || '

## 遇到的阻碍

-' || char(32) || '

## 下周计划

- [ ] '),
('meeting','会议纪要','{{日期}} 会议纪要','## 议题与参会人



## 决策



## 行动项

- [ ] ');

-- Track text revisions, including saves made by older clients. Restore is a
-- normal new save, so it never destroys the user''s most recent revision.
CREATE TABLE note_versions(
    note_id TEXT NOT NULL,
    version INTEGER NOT NULL,
    title TEXT NOT NULL,
    content TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY(note_id,version)
);
CREATE TRIGGER note_save_version BEFORE UPDATE ON notes
WHEN old.title<>new.title OR old.content<>new.content
BEGIN
    INSERT INTO note_versions VALUES(old.id,old.version,old.title,old.content,old.updated_at);
END;
CREATE TABLE note_trash(
    id TEXT PRIMARY KEY NOT NULL, title TEXT NOT NULL, content TEXT NOT NULL,
    created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, version INTEGER NOT NULL,
    pinned INTEGER NOT NULL, archived INTEGER NOT NULL,
    tags_json TEXT NOT NULL, deleted_at INTEGER NOT NULL
);
CREATE INDEX idx_note_trash_recent ON note_trash(deleted_at DESC,id);
CREATE TRIGGER note_store_deleted BEFORE DELETE ON notes
BEGIN
    INSERT INTO note_trash
    SELECT old.id,old.title,old.content,old.created_at,old.updated_at,old.version,
        coalesce((SELECT pinned FROM note_attributes WHERE note_id=old.id),0),
        coalesce((SELECT archived FROM note_attributes WHERE note_id=old.id),0),
        (SELECT json_group_array(tag_id) FROM note_tags WHERE note_id=old.id),
        CAST(unixepoch('subsec')*1000 AS INTEGER);
END;

CREATE INDEX idx_review_created ON tasks(created_at,logical_id);
CREATE INDEX idx_review_completed ON tasks(completed_at,logical_id) WHERE completed_at IS NOT NULL;
CREATE INDEX idx_review_days ON tasks(planned_date,id) WHERE parent_id IS NULL;

-- Old databases have no assignment events. Seed from available metadata,
-- then remember only real additions, not later edits to the task's title.
CREATE TABLE tag_usage_events(
 tag_id TEXT PRIMARY KEY NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
 last_used INTEGER NOT NULL
);
INSERT INTO tag_usage_events(tag_id,last_used)
 SELECT g.id,max(t.updated_at) FROM tasks t,json_each(t.tags_json) j JOIN tags g ON g.id=j.value GROUP BY g.id;
CREATE TRIGGER tag_usage_on_task_insert AFTER INSERT ON tasks WHEN new.tags_json<>'[]'
BEGIN
 INSERT INTO tag_usage_events(tag_id,last_used)
 SELECT g.id,new.updated_at FROM json_each(new.tags_json) j JOIN tags g ON g.id=j.value WHERE true
 ON CONFLICT(tag_id) DO UPDATE SET last_used=max(excluded.last_used,last_used);
END;
CREATE TRIGGER tag_usage_on_task_update AFTER UPDATE OF tags_json ON tasks WHEN old.tags_json<>new.tags_json
BEGIN
 INSERT INTO tag_usage_events(tag_id,last_used)
 SELECT g.id,new.updated_at FROM json_each(new.tags_json) j JOIN tags g ON g.id=j.value
 WHERE NOT EXISTS(SELECT 1 FROM json_each(old.tags_json) o WHERE o.value=j.value)
 ON CONFLICT(tag_id) DO UPDATE SET last_used=max(excluded.last_used,last_used);
END;
CREATE TRIGGER tag_usage_on_note_insert AFTER INSERT ON note_tags
BEGIN
 INSERT INTO tag_usage_events VALUES(new.tag_id,CAST(unixepoch('subsec')*1000 AS INTEGER))
 ON CONFLICT(tag_id) DO UPDATE SET last_used=max(excluded.last_used,last_used);
END;
