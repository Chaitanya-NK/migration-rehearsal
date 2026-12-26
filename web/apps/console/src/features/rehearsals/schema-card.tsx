import { useState } from "react";
import { Alert, Button, CodeBlock, CodeEditor, FileCodeIcon, formatBytes } from "@rehearsal/ui";
import { useMutation, useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { SqlDropzone } from "./sql-dropzone";

export type Schema = { sql: string; /** A file or an earlier rehearsal. */ from: string };

type SchemaCardProps = { schema: Schema | null; onChange: (schema: Schema | null) => void };

const dumpCommand =
  'pg_dump --schema-only --no-owner --no-privileges "$DATABASE_URL" > schema.sql\n';

/** Asks for the schema: from a file, from the last rehearsal, or pasted. */
export function SchemaCard({ schema, onChange }: SchemaCardProps) {
  const [pasting, setPasting] = useState(false);

  const latest = useQuery({
    queryKey: ["rehearsals", "latest"],
    queryFn: ({ signal }) => api.listRehearsals({ limit: 1 }, signal),
    enabled: schema === null,
  }).data?.items[0];
  const reuse = useMutation({
    mutationFn: (id: string) => api.rehearsal(id),
    onSuccess: (earlier) => {
      setPasting(false);
      onChange({ sql: earlier.schemaSql, from: earlier.name });
    },
  });

  if (schema && !pasting) {
    return (
      <Card title="Schema before the migration">
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex size-10 items-center justify-center rounded-lg bg-surface-overlay text-muted">
            <FileCodeIcon size={18} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="truncate font-mono text-[13px]">{schema.from}</div>
            <div className="text-xs text-subtle">
              {formatBytes(new Blob([schema.sql]).size)} of SQL, without any data
            </div>
          </div>
          <Button type="button" variant="outline" size="sm" onClick={() => onChange(null)}>
            Change
          </Button>
        </div>
      </Card>
    );
  }

  return (
    <Card
      title="Schema before the migration"
      description="Only the structure. We fill the tables with invented rows, so your data never leaves your database."
      aside={
        <div className="flex flex-wrap gap-2">
          {latest ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={reuse.isPending}
              onClick={() => reuse.mutate(latest.id)}
            >
              Use the last one
            </Button>
          ) : null}
          <Button type="button" variant="outline" size="sm" onClick={() => setPasting(!pasting)}>
            {pasting ? "Choose a file" : "Paste it"}
          </Button>
        </div>
      }
    >
      {pasting ? (
        <CodeEditor
          value={schema?.sql ?? ""}
          onValueChange={(sql) => onChange(sql ? { sql, from: "Pasted schema" } : null)}
          language="sql"
          filename="schema.sql"
          height={220}
        />
      ) : (
        <>
          <SqlDropzone
            title="Drop schema.sql here"
            hint="Up to 20 MB"
            maxSize={20 << 20}
            onRead={(sql, from) => onChange({ sql, from })}
          />
          <CodeBlock
            files={{ name: "Make the file with this command", language: "bash", code: dumpCommand }}
            showLineNumbers={false}
          />
        </>
      )}
      {reuse.error ? (
        <Alert tone="danger" title="The last schema could not be loaded">
          {reuse.error.message}
        </Alert>
      ) : null}
    </Card>
  );
}
