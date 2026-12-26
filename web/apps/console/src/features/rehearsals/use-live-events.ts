import { useEffect, useEffectEvent, useState } from "react";
import type { RehearsalEvent } from "@rehearsal/api-client";
import { api } from "@/lib/api";
import { addEvent } from "./live";

/**
 * Follows a rehearsal until it ends. One that is over sends its whole recording at
 * once. While enabled is false, it asks for nothing.
 */
export function useLiveEvents(id: string, enabled: boolean, onEnd: () => void) {
  const [events, setEvents] = useState<RehearsalEvent[]>([]);
  const [connected, setConnected] = useState(true);
  const [over, setOver] = useState(false);
  const end = useEffectEvent(onEnd);

  useEffect(() => {
    if (!enabled) return;
    return api.watchRehearsal(id, {
      onEvent: (event) => setEvents((old) => addEvent(old, event)),
      onEnd: () => {
        setOver(true);
        end();
      },
      onConnection: setConnected,
    });
  }, [id, enabled]);
  return { events, connected, over };
}
