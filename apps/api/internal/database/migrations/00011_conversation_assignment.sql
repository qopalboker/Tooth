-- +goose Up
ALTER TABLE conversations ADD COLUMN assignee_id uuid REFERENCES staff_accounts(id);

CREATE TABLE conversation_assignment_operations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    conversation_id uuid NOT NULL REFERENCES conversations(id),
    actor_id uuid NOT NULL REFERENCES staff_accounts(id),
    actor_role text NOT NULL CHECK (actor_role IN ('doctor', 'assistant', 'secretary', 'superadmin')),
    previous_assignee_id uuid REFERENCES staff_accounts(id),
    assignee_id uuid NOT NULL REFERENCES staff_accounts(id),
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    request_key text NOT NULL,
    UNIQUE (conversation_id, actor_id, request_key)
);

CREATE VIEW conversation_assignment_history AS
    SELECT id, conversation_id, actor_id, actor_role, previous_assignee_id, assignee_id, occurred_at
    FROM conversation_assignment_operations
    WHERE previous_assignee_id IS DISTINCT FROM assignee_id;

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'conversation assignment rollback requires a reviewed restore';
END $$;
-- +goose StatementEnd
