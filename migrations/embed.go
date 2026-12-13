package migrations

import _ "embed"

//go:embed 00001_initial_schema.sql
var InitialSchema string

//go:embed 00002_workspace_directory_and_security_rule_keys.sql
var WorkspaceDirectoryAndSecurityRuleKeys string
