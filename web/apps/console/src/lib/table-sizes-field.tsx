import { useState } from "react";
import {
  Alert,
  Button,
  CodeBlock,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  Textarea,
} from "@rehearsal/ui";
import { describeTableSizes, hasSizes, readTableSizes, type TableSizes } from "./table-sizes";
import query from "./table-sizes.sql?raw";

type TableSizesFieldProps = { value: TableSizes; onChange: (value: TableSizes) => void };

/** Lets somebody give every table its size in production. */
export function TableSizesField({ value, onChange }: TableSizesFieldProps) {
  const [open, setOpen] = useState(false);
  return (
    <>
      {hasSizes(value) ? (
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-border p-3">
          <span className="basis-full text-xs text-muted [overflow-wrap:anywhere]">
            {describeTableSizes(value)}
          </span>
          <Button type="button" variant="outline" size="sm" onClick={() => setOpen(true)}>
            Update
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={() => onChange({})}>
            Remove
          </Button>
        </div>
      ) : (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="self-start"
          onClick={() => setOpen(true)}
        >
          Use my real table sizes
        </Button>
      )}
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent size="lg">
          {open ? (
            <Ask
              onClose={() => setOpen(false)}
              onRead={(sizes) => {
                onChange(sizes);
                setOpen(false);
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  );
}

type AskProps = { onClose: () => void; onRead: (sizes: TableSizes) => void };

function Ask({ onClose, onRead }: AskProps) {
  const [text, setText] = useState("");
  let sizes: TableSizes | undefined;
  let problem: string | undefined;
  if (text.trim()) {
    try {
      sizes = readTableSizes(text);
    } catch (error) {
      problem =
        error instanceof SyntaxError ? "This JSON is not complete." : (error as Error).message;
    }
  }
  return (
    <>
      <DialogHeader>
        <DialogTitle>Your real table sizes</DialogTitle>
        <DialogDescription>
          Run this in production. It reads only the estimates that PostgreSQL keeps anyway, so it
          takes a moment and touches none of your rows.
        </DialogDescription>
      </DialogHeader>
      <div className="flex min-w-0 flex-col gap-4">
        <CodeBlock
          files={{ name: "table-sizes.sql", language: "sql", code: query }}
          className="max-h-56 overflow-auto"
        />
        <Field label="The result" htmlFor="table-sizes" error={problem}>
          <Textarea
            id="table-sizes"
            value={text}
            invalid={!!problem}
            spellCheck={false}
            placeholder={'{ "orders" : 48201330, "customers" : 1204511, "countries" : 249 }'}
            className="max-h-48 font-mono text-[13px]"
            onChange={(event) => setText(event.target.value)}
          />
        </Field>
        {sizes ? <Alert tone="success" title={describeTableSizes(sizes)} /> : null}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          Cancel
        </Button>
        <Button type="button" disabled={!sizes} onClick={() => sizes && onRead(sizes)}>
          Use these sizes
        </Button>
      </DialogFooter>
    </>
  );
}
