SELECT json_object_agg(name, rows)
FROM (
    SELECT CASE n.nspname WHEN 'public' THEN '' ELSE n.nspname || '.' END || c.relname AS name,
           coalesce(
               (SELECT sum(greatest(p.reltuples, 0)::float8)
                FROM pg_partition_tree(c.oid) t JOIN pg_class p ON p.oid = t.relid
                WHERE t.isleaf AND c.relkind = 'p'),
               c.reltuples
           )::bigint AS rows
    FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
      AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
) t
WHERE rows > 0;
