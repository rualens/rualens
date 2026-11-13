-- +goose Up
-- Groups sent by external identity providers at the last sign-in through the
-- bundled Zitadel, keyed by the provider and the user's id there. user_id is
-- the Zitadel user, known once the user exists; RuaLens adds the groups of
-- that user to the tokens Zitadel issues.
CREATE TABLE zitadel_idp_groups (
    idp_id           text NOT NULL,
    external_user_id text NOT NULL,
    user_id          text,
    groups           text[] NOT NULL,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (idp_id, external_user_id)
);
CREATE INDEX zitadel_idp_groups_user_idx ON zitadel_idp_groups (user_id, updated_at DESC);

-- +goose Down
DROP TABLE zitadel_idp_groups;
