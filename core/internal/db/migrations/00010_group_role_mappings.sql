-- +goose Up
-- Organization roles granted by the groups of the identity provider.
CREATE TABLE group_role_mappings (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    group_name text NOT NULL,
    role       text NOT NULL CHECK (role IN ('owner', 'admin', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, group_name)
);
CREATE INDEX group_role_mappings_group_idx ON group_role_mappings (group_name);

-- Memberships from group mappings are kept in sync with the user's groups;
-- manual ones (created, invited or edited by hand) are never changed by it.
ALTER TABLE memberships ADD COLUMN source text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'idp'));

-- Groups from the last profile sync; NULL until the provider sent them.
ALTER TABLE users ADD COLUMN groups text[];

-- +goose Down
ALTER TABLE users DROP COLUMN groups;
ALTER TABLE memberships DROP COLUMN source;
DROP TABLE group_role_mappings;
