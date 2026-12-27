import { useEffect, useRef, useState } from "react";
import { Alert, FileDropzone, FileItem } from "@rehearsal/ui";

type Reading = { name: string; size: number; progress: number; status: "uploading" | "done" };

type SqlDropzoneProps = {
  title: string;
  hint: string;
  maxSize: number;
  onRead: (sql: string, name: string) => void;
};

const sleep = (ms: number) => new Promise((done) => setTimeout(done, ms));

// Reading a file from the same computer takes a few milliseconds, which looks as if
// nothing happened. So the bar takes its time, and the check mark stays for a moment.
const barMs = 900;
const doneMs = 500;

/** Takes one .sql file, and shows its progress before handing over the text. */
export function SqlDropzone({ title, hint, maxSize, onRead }: SqlDropzoneProps) {
  const [reading, setReading] = useState<Reading | null>(null);
  const [problem, setProblem] = useState("");
  const onPage = useRef(true);
  useEffect(() => {
    onPage.current = true;
    return () => {
      onPage.current = false;
    };
  }, []);

  const read = async (file: File) => {
    setProblem("");
    const about = { name: file.name, size: file.size };
    try {
      const text = file.text();
      const start = performance.now();
      for (let part = 0; part < 1; await sleep(50)) {
        part = Math.min(1, (performance.now() - start) / barMs);
        setReading({ ...about, progress: part * 100, status: "uploading" });
      }
      const sql = await text;
      setReading({ ...about, progress: 100, status: "done" });
      await sleep(doneMs);
      if (onPage.current) onRead(sql, file.name);
    } catch {
      setProblem("The browser could not read it. Try to choose it again.");
    }
    setReading(null);
  };

  return (
    <>
      {reading ? (
        <div
          role="status"
          aria-label={`Loading ${reading.name}`}
          className="flex min-h-[158px] items-center rounded-2xl border-[1.5px] border-dashed border-accent bg-accent-soft/50 px-6"
        >
          <FileItem {...reading} className="mx-auto w-full max-w-md" />
        </div>
      ) : (
        <FileDropzone
          multiple={false}
          accept=".sql"
          maxSize={maxSize}
          title={title}
          hint={hint}
          className="min-h-[158px] justify-center py-6"
          onFiles={([file]) => void (file && read(file))}
          onReject={([rejected]) => setProblem(rejected?.reason ?? "")}
        />
      )}
      {problem ? (
        <Alert tone="danger" title="That file cannot be used">
          {problem}
        </Alert>
      ) : null}
    </>
  );
}
