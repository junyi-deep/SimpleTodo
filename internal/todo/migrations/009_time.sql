ALTER TABLE focus_sessions ADD COLUMN net_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE focus_sessions ADD COLUMN adjusted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE focus_sessions ADD COLUMN is_break INTEGER NOT NULL DEFAULT 0;
ALTER TABLE focus_sessions ADD COLUMN away_seconds INTEGER NOT NULL DEFAULT 0;
UPDATE focus_sessions SET net_seconds=CASE
 WHEN state='completed' THEN duration_seconds
 WHEN state='stopped' THEN coalesce(min(duration_seconds,max(0,(finished_at-started_at)/1000),max(duration_seconds-remaining_seconds,duration_seconds-(deadline_at-finished_at+999)/1000)),max(0,duration_seconds-remaining_seconds))
 ELSE duration_seconds-remaining_seconds END;
UPDATE focus_sessions SET remaining_seconds=duration_seconds-net_seconds WHERE state IN ('completed','stopped');
CREATE INDEX ix_focus_recent ON focus_sessions(started_at DESC);
CREATE TABLE focus_queue(day TEXT NOT NULL, task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE, position INTEGER NOT NULL, PRIMARY KEY(day,task_id));
ALTER TABLE countdowns ADD COLUMN alarm_time TEXT NOT NULL DEFAULT '00:00';
ALTER TABLE countdowns ADD COLUMN short_month TEXT NOT NULL DEFAULT 'last';
ALTER TABLE countdowns ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;
ALTER TABLE countdowns ADD COLUMN on_calendar INTEGER NOT NULL DEFAULT 0;
CREATE TABLE reminder_options(
 id INTEGER PRIMARY KEY CHECK(id=1), quiet_start TEXT NOT NULL,quiet_end TEXT NOT NULL,
 private INTEGER NOT NULL DEFAULT 0, quiet INTEGER NOT NULL DEFAULT 0
);
INSERT INTO reminder_options (id,quiet_start,quiet_end) VALUES(1,'22:00','08:00');
CREATE TABLE reminder_rules(
 logical_id TEXT PRIMARY KEY,task_id TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN('daily','once','start','end')),
 fire_at INTEGER NOT NULL, offset_minutes INTEGER NOT NULL,
 allow_quiet INTEGER NOT NULL, generation INTEGER NOT NULL, clock TEXT NOT NULL
);
CREATE INDEX ix_task_notice_source ON notification_jobs(source_id,state) WHERE source_type='task';
CREATE INDEX ix_reminder_task ON reminder_rules(task_id);
CREATE TRIGGER cancel_removed_reminders AFTER DELETE ON tasks
BEGIN
 UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=OLD.id AND state IN ('pending','quiet');
 DELETE FROM reminder_rules WHERE task_id=OLD.id AND (kind!='daily' OR NOT EXISTS(SELECT 1 FROM tasks WHERE logical_id=OLD.logical_id));
 UPDATE reminder_rules SET task_id=(SELECT id FROM tasks WHERE logical_id=OLD.logical_id ORDER BY status='pending' DESC,planned_date DESC LIMIT 1) WHERE task_id=OLD.id AND kind='daily';
END;
CREATE TRIGGER cancel_done_reminders AFTER UPDATE OF status ON tasks WHEN NEW.status<>'pending'
BEGIN
 UPDATE notification_jobs SET state='cancelled' WHERE source_type='task' AND source_id=NEW.id AND state IN ('pending','quiet');
END;
