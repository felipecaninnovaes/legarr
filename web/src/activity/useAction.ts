import { useCallback, useRef, useState } from "react";
import { errorMessage } from "../messages";

type Outcome = { error?: string; notice?: string };

// Longer than the gap in a double click.
const PAUSE = 500;

/**
 * Runs actions on jobs, one at a time: keeps the outcome to show and
 * refreshes the list afterwards. The action may return a notice.
 */
export function useAction(refresh: () => Promise<void>) {
  const [outcome, setOutcome] = useState<Outcome>({});
  const [busy, setBusy] = useState(false);
  const locked = useRef(false); // state would be late for a double click
  const run = useCallback(
    async (action: () => Promise<string | undefined>) => {
      if (locked.current) return;
      locked.current = true;
      setBusy(true);
      setOutcome({});
      try {
        setOutcome({ notice: await action() });
      } catch (e) {
        setOutcome({ error: errorMessage(e) });
      }
      await refresh();
      // The refresh may remove the button that had the focus. Without this,
      // the keyboard would start over from the top of the document.
      setTimeout(() => {
        if (document.activeElement === document.body)
          document.querySelector("main")?.focus();
      });
      // It may also move another job under the pointer: the second click of
      // a double click must not reach it.
      setTimeout(() => {
        locked.current = false;
        setBusy(false);
      }, PAUSE);
    },
    [refresh],
  );
  return { ...outcome, busy, run };
}
