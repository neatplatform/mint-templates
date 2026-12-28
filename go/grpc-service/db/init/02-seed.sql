-- Seed data for local development and testing.
--
-- Scripts in this directory are mounted into /docker-entrypoint-initdb.d,
-- and the postgres image runs them in lexical order the first time it starts with an empty data volume.
--


INSERT INTO metadata (id, name, content_type, size_bytes, checksum_sha256, created_at, updated_at) VALUES
  ('01a27f50-128a-72ff-ba22-958d3959c3dc', 'README.md', 'text/markdown', 2048, '0844cf1314ace527378921ed85f32a002a69482b8b269d2bd87d6690dfb7e10e', '2026-09-01 09:00:00+00', '2026-09-01 09:00:00+00'),
  ('01a27f50-66f1-748c-974e-3e556fbea569', 'report.pdf', 'application/pdf', 1572864, '54430dfdbf24ae01228a0439df1348b72ba08e644b97e1de64c3eebce61fb87c', '2026-09-07 10:27:06+00', '2026-09-08 19:08:19+00'),
  ('01a27f50-b02a-77eb-86b6-5bee84c71426', 'invoice.csv', 'text/csv', 8192, 'db4ed62a281e4042021a95cc1d0920a2413bb6756ec8e2d99ee24995230a0970', '2026-10-12 14:45:30+00', '2026-10-12 14:45:30+00'),
  ('01a27f50-ce61-7769-b0dc-e9d406047e56', 'logo.png', 'image/png', 65536, 'ca38beb3c9547b7a7b65205bddc6db562b8d6f506e4ec4a67c36a4424bbc64d7', '2026-11-03 08:15:00+00', '2026-11-20 16:42:11+00'),
  ('01a27f50-f2bc-732b-8502-84916097746e', 'backup.tar.gz', 'application/gzip', 104857600, '2fde1d146d29c16fd6b7ad68d7e2770a63131431173affe18e70157767acf593', '2026-12-01 22:00:00+00', '2026-12-01 22:00:00+00');
