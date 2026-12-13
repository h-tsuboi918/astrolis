CREATE TABLE astrolis_workspace_directory (
    workspace_id UUID PRIMARY KEY REFERENCES workspaces (id) ON DELETE CASCADE
);

ALTER TABLE security_rules
    DROP CONSTRAINT security_rules_snapshot_id_logical_key_key,
    ADD UNIQUE (snapshot_id, security_policy_id, logical_key);
