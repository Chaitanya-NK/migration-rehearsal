import { useState } from "react";
import type { Rehearsal } from "@rehearsal/api-client";
import {
  Alert,
  Button,
  CodeEditor,
  Field,
  Input,
  PlayIcon,
  SegmentedControl,
  Slider,
  Spinner,
  Switch,
} from "@rehearsal/ui";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { Page } from "@/lib/page";
import { Hints } from "./hints";
import { type Schema, SchemaCard } from "./schema-card";
import { SqlDropzone } from "./sql-dropzone";

const rowChoices = [
  { value: "10000", label: "10K" },
  { value: "100000", label: "100K" },
  { value: "1000000", label: "1M" },
  { value: "5000000", label: "5M" },
];
const versions = ["14", "15", "16", "17"].map((v) => ({ value: v, label: v }));

/** With ?from=<id> in the address, the form starts with that rehearsal. */
export function NewRehearsalPage() {
  const from = useSearchParams()[0].get("from");
  const source = useQuery({
    queryKey: ["rehearsal", from],
    queryFn: ({ signal }) => api.rehearsal(from!, signal),
    enabled: from !== null,
  });

  return (
    <Page
      title="New rehearsal"
      description="Paste a migration. It runs on a throwaway database, never on yours."
      parents={[{ label: "Rehearsals", href: "/" }]}
    >
      {source.isLoading ? (
        <div className="flex items-center gap-3 text-muted" role="status">
          <Spinner size="sm" /> Loading the earlier rehearsal…
        </div>
      ) : (
        <>
          {source.error ? (
            <Alert tone="warning" title="The earlier rehearsal could not be loaded">
              {source.error.message} You can still start a new one.
            </Alert>
          ) : null}
          <Form key={source.data?.id} source={source.data} />
        </>
      )}
    </Page>
  );
}

function Form({ source }: { source?: Rehearsal }) {
  const [name, setName] = useState(source?.name ?? "");
  const [migration, setMigration] = useState(source?.migrationSql ?? "");
  const [schema, setSchema] = useState<Schema | null>(
    source ? { sql: source.schemaSql, from: source.name } : null,
  );
  const [version, setVersion] = useState(String(source?.settings.postgresVersion ?? 17));
  const [rows, setRows] = useState(String(source?.settings.rows ?? 100_000));
  const [traffic, setTraffic] = useState(source?.settings.trafficRate ?? 200);
  const [oneTransaction, setOneTransaction] = useState(source?.settings.oneTransaction ?? false);

  const [safer, setSafer] = useState(source?.settings.safer ?? true);
  const [twoSizes, setTwoSizes] = useState(source?.settings.twoSizes ?? true);

  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const create = useMutation({
    mutationFn: () =>
      api.createRehearsal({
        name,
        migrationSql: migration,
        schemaSql: schema?.sql ?? "",
        settings: {
          postgresVersion: Number(version),
          rows: Number(rows),
          trafficRate: traffic,
          oneTransaction,
          safer,
          twoSizes,
        },
      }),
    onSuccess: (created) => {
      void queryClient.invalidateQueries({ queryKey: ["rehearsals"] });
      void navigate(`/rehearsals/${created.id}`);
    },
  });

  // An earlier rehearsal can have a number that is not one of our choices.
  const rowOptions = rowChoices.some((c) => c.value === rows)
    ? rowChoices
    : [{ value: rows, label: Number(rows).toLocaleString("en") }, ...rowChoices];

  return (
    <form
      className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_380px]"
      onSubmit={(event) => {
        event.preventDefault();
        create.mutate();
      }}
      // The old complaint may no longer be true.
      onInput={() => {
        if (create.isError) create.reset();
      }}
    >
      <div className="flex min-w-0 flex-col gap-4">
        <CodeEditor
          value={migration}
          onValueChange={setMigration}
          language="sql"
          filename={name.trim() ? `${name.trim()}.sql` : "migration.sql"}
          height={320}
        />
        <Hints migration={migration} oneTransaction={oneTransaction} />
        <SqlDropzone
          title="Or drop a .sql file here"
          hint="One migration file, up to 1 MB"
          maxSize={1 << 20}
          onRead={(sql, file) => {
            setMigration(sql);
            setName((current) => current || file.replace(/\.sql$/i, ""));
          }}
        />
        <SchemaCard schema={schema} onChange={setSchema} />
      </div>

      <div className="flex flex-col gap-4 xl:sticky xl:top-8">
        <Card title="Test conditions">
          <Field label="Name" htmlFor="name">
            <Input
              id="name"
              value={name}
              maxLength={100}
              placeholder="add_orders_status_index"
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
          <Field label="PostgreSQL version">
            <SegmentedControl
              aria-label="PostgreSQL version"
              options={versions}
              defaultValue="17"
              value={version}
              onValueChange={setVersion}
            />
          </Field>
          <Field label="Rows in each table" hint="Closer to production gives better timings.">
            <SegmentedControl
              aria-label="Rows in each table"
              options={rowOptions}
              defaultValue="100000"
              value={rows}
              onValueChange={setRows}
            />
          </Field>
          <Field label="Requests per second" hint="Half of them read, and half of them write.">
            <Slider
              aria-label="Requests per second"
              min={20}
              max={1000}
              step={20}
              value={[traffic]}
              onValueChange={([value]) => setTraffic(value ?? traffic)}
              showValue
              className="mb-1"
            />
          </Field>
          <div className="flex flex-col gap-4 border-t border-border pt-4">
            <Switch
              label="Run in one transaction"
              description="Many migration tools do this. Every lock then lasts until the end."
              checked={oneTransaction}
              onCheckedChange={setOneTransaction}
            />
            <Switch
              label="Rehearse a safer version"
              description="If this one is not safe, we write a safer version and run it on a fresh copy."
              checked={safer}
              onCheckedChange={setSafer}
            />
            <Switch
              label="Repeat at two table sizes"
              description="Shows how the wait grows with your data. It takes a little longer."
              checked={twoSizes}
              onCheckedChange={setTwoSizes}
            />
          </div>
          <Button type="submit" className="w-full" disabled={create.isPending}>
            <PlayIcon size={16} />
            {create.isPending ? "Starting…" : "Start rehearsal"}
          </Button>
        </Card>
        {create.error ? (
          <Alert tone="danger" title="The rehearsal did not start">
            <span className="whitespace-pre-line">{create.error.message}</span>
          </Alert>
        ) : null}
      </div>
    </form>
  );
}
