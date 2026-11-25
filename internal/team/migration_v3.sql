-- Presentation only; old Bots keep the default whale and theme accent.
-- Identifiers are bounded, forward-compatible values, never paths or markup.
ALTER TABLE bots ADD COLUMN avatar_shape TEXT NOT NULL DEFAULT '' CHECK(length(avatar_shape)<=64);
ALTER TABLE bots ADD COLUMN avatar_color TEXT NOT NULL DEFAULT '' CHECK(length(avatar_color)<=64);
