-- Schemas for the files database.
--
-- Scripts in this directory are mounted into /docker-entrypoint-initdb.d,
-- and the postgres image runs them in lexical order the first time it starts with an empty data volume.
--
-- Primary keys default to UUID v7 rather than v4.
-- A primary key is backed by a B-tree index, which keeps its values in sorted order.
-- Random v4 ids land anywhere in the B-tree index, so inserts are scattered across its pages.
-- As the table grows, that causes more page splits, a larger B-tree index and a lower cache hit rate.
-- The first 48 bits of a v7 id are a millisecond timestamp, so new ids sort after existing ones
-- and are appended near the end of the B-tree index, much like an auto-increment key.
--


-- metadata holds the canonical metadata of files.
CREATE TABLE IF NOT EXISTS metadata (
  id               UUID         PRIMARY KEY DEFAULT uuidv7(),
  name             TEXT         NOT NULL CHECK (name <> ''),
  content_type     TEXT         NOT NULL CHECK (content_type <> ''),
  size_bytes       BIGINT       NOT NULL CHECK (size_bytes >= 0),
  checksum_sha256  TEXT         NOT NULL CHECK (checksum_sha256 ~ '^[0-9a-f]{64}$'),
  created_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ  NOT NULL DEFAULT now()
);
