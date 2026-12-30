import { useEffect, useEffectEvent, useState } from "react";
import type { RehearsalEvent } from "@rehearsal/api-client";
import { api } from "@/lib/api";
import { addEvent } from "./live";
import { useRecordedEvents } from "./recording";

/**
 * Follows a rehearsal until it ends. One that is over sends its whole recording at
 * once. While enabled is false, it asks for nothing.
 */
export function useLiveEvents(id: string, enabled: boolean, onEnd: () => void) {
  const [events, setEvents] = useState<RehearsalEvent[]>([]);
  const [connected, setConnected] = useState(true);
  const [over, setOver] = useState(false);
  const end = useEffectEvent(onEnd);
  const recorded = useRecordedEvents(id);

  useEffect(() => {
    if (!enabled || recorded) return;
    return api.watchRehearsal(id, {
      onEvent: (event) => setEvents((old) => addEvent(old, event)),
      onEnd: () => {
        setOver(true);
        end();
      },
      onConnection: setConnected,
    });
  }, [id, enabled, recorded]);
  if (recorded) return { events: recorded, connected: true, over: true };
  return { events, connected, over };
}
