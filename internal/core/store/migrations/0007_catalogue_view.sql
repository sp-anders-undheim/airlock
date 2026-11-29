-- Work item 08 (E1): the web catalogue view (sort, grouping, favourites first, hidden columns) is saved per user.
ALTER TABLE prefs ADD COLUMN catalogue_view JSONB NOT NULL DEFAULT '{}';
