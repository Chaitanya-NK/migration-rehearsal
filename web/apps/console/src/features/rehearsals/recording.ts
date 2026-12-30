import { createContext, useContext } from "react";
import type { RehearsalEvent } from "@rehearsal/api-client";

type Recording = {
  /** What happened in each rehearsal, by its ID. */
  events: Record<string, RehearsalEvent[]>;
  /** The address of a rehearsal. */
  path: (id: string) => string;
};

/** Set on the public sample, whose rehearsals are not on any server. */
export const RecordingContext = createContext<Recording | null>(null);

const usual = (id: string) => `/rehearsals/${id}`;

export const useRehearsalPath = () => useContext(RecordingContext)?.path ?? usual;

export const useRecordedEvents = (id: string) => useContext(RecordingContext)?.events[id];

export const useIsSample = () => useContext(RecordingContext) !== null;
