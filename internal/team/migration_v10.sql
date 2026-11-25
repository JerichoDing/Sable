CREATE TABLE run_execution (
 team_id TEXT NOT NULL,
 run_id TEXT NOT NULL,
 evidence TEXT NOT NULL,
 PRIMARY KEY(team_id,run_id),
 FOREIGN KEY(team_id,run_id) REFERENCES runs(team_id,id)
) STRICT;
CREATE TRIGGER immutable_run_execution BEFORE UPDATE ON run_execution
BEGIN SELECT RAISE(ABORT,'run execution evidence is immutable'); END;
