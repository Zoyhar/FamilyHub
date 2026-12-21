-- Appearance follows the user across devices, like the language.
ALTER TABLE users ADD COLUMN theme TEXT NOT NULL DEFAULT 'system' CHECK (theme IN ('system', 'light', 'dark'));
ALTER TABLE users ADD COLUMN accent TEXT NOT NULL DEFAULT 'terracotta';
