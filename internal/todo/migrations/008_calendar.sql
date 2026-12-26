-- Calendar state is deliberately separate from a task's date range.
CREATE TABLE calendar_preferences(
 id INTEGER PRIMARY KEY CHECK(id=1), work_start INTEGER NOT NULL, work_end INTEGER NOT NULL,
 lunch_start INTEGER NOT NULL,lunch_end INTEGER NOT NULL,
 buffer_before INTEGER NOT NULL,buffer_after INTEGER NOT NULL
);
INSERT INTO calendar_preferences VALUES(1,540,1080,720,780,0,0);
CREATE TABLE calendar_sources(
 id TEXT PRIMARY KEY, name TEXT NOT NULL, account TEXT NOT NULL, busy_only INTEGER NOT NULL DEFAULT 0,
 synced INTEGER NOT NULL DEFAULT 0, covered_from INTEGER NOT NULL DEFAULT 0, covered_until INTEGER NOT NULL DEFAULT 0,
 error TEXT NOT NULL DEFAULT ''
);
INSERT INTO calendar_sources(id,name,account,synced)
 SELECT value,'本机日历','',last_sync FROM local_calendar_config,json_each(sources_json);
CREATE INDEX idx_calendar_source ON local_calendar_events(calendar_id);
CREATE TABLE calendar_blocks(
 logical_id TEXT NOT NULL, day TEXT NOT NULL,
 start_minute INTEGER NOT NULL, end_minute INTEGER NOT NULL,
 PRIMARY KEY(logical_id,day), CHECK(0<=start_minute AND start_minute<end_minute AND end_minute<=1440)
);
CREATE INDEX idx_calendar_block_day ON calendar_blocks(day);
CREATE TABLE calendar_milestones(logical_id TEXT PRIMARY KEY,day TEXT NOT NULL);
CREATE TABLE calendar_links(
 logical_id TEXT PRIMARY KEY, calendar_id TEXT NOT NULL, event_key TEXT NOT NULL, event_start INTEGER NOT NULL,
 event_end INTEGER NOT NULL, anchor TEXT NOT NULL CHECK(anchor IN ('before','after')),
 new_start INTEGER, new_end INTEGER, cancelled INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_calendar_links_source ON calendar_links(calendar_id);
CREATE TABLE calendar_workdays(day TEXT PRIMARY KEY,working INTEGER NOT NULL CHECK(working IN(0,1)));
CREATE TABLE calendar_rest_skips(task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,day TEXT NOT NULL);
CREATE INDEX idx_calendar_rest_day ON calendar_rest_skips(day);
