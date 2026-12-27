import { useState } from "react";
import { Alert, Button, Field, Input } from "@rehearsal/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { api } from "@/lib/api";
import { Card } from "@/lib/card";
import { ConditionFields, usualConditions } from "@/lib/conditions";
import { Page } from "@/lib/page";
import { type Schema, SchemaCard } from "@/lib/schema-card";

export function NewProjectPage() {
  const [name, setName] = useState("");
  const [schema, setSchema] = useState<Schema | null>(null);
  const [conditions, setConditions] = useState(usualConditions);
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const create = useMutation({
    mutationFn: () =>
      api.createProject({ name, schemaSql: schema?.sql ?? "", settings: conditions }),
    onSuccess: (created) => {
      queryClient.setQueryData(["project", created.id], created);
      void queryClient.invalidateQueries({ queryKey: ["projects"] });
      void navigate(`/projects/${created.id}`);
    },
  });
  const change =
    <T,>(set: (value: T) => void) =>
    (value: T) => {
      set(value);
      if (create.isError) create.reset(); // the old complaint may no longer be true
    };

  return (
    <Page
      title="New project"
      description="Add the schema once, and use it for every migration of this database."
      parents={[{ label: "Projects", href: "/projects" }]}
    >
      <form
        className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_380px]"
        onSubmit={(event) => {
          event.preventDefault();
          create.mutate();
        }}
      >
        <div className="flex min-w-0 flex-col gap-4">
          <Card title="Name">
            <Field
              label="Project name"
              htmlFor="name"
              hint="The name of your application or its database."
            >
              <Input
                id="name"
                value={name}
                maxLength={60}
                placeholder="storefront"
                autoFocus
                onChange={(event) => change(setName)(event.target.value)}
              />
            </Field>
          </Card>
          <SchemaCard schema={schema} onChange={change(setSchema)} />
        </div>
        <div className="flex flex-col gap-4 xl:sticky xl:top-8">
          <Card
            title="Test conditions"
            description="Every new rehearsal starts with these. You can still change them each time."
          >
            <ConditionFields value={conditions} onChange={change(setConditions)} />
            <Button type="submit" className="w-full" disabled={create.isPending}>
              {create.isPending ? "Creating…" : "Create project"}
            </Button>
          </Card>
          {create.error ? (
            <Alert tone="danger" title="The project was not created">
              <span className="whitespace-pre-line">{create.error.message}</span>
            </Alert>
          ) : null}
        </div>
      </form>
    </Page>
  );
}
