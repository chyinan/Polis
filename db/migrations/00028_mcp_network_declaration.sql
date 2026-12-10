-- +goose Up
-- Operators declare whether an MCP server reaches external networks. The
-- declaration is recorded in qualification and tool-call egress evidence so
-- audits never report an external-network server as local-only.
ALTER TABLE mcp_server_definitions
 ADD COLUMN network text NOT NULL DEFAULT 'none' CHECK(network IN ('none','external'));

-- +goose Down
ALTER TABLE mcp_server_definitions DROP COLUMN network;
