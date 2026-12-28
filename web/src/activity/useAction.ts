import { useCallback, useState } from "react";
import { errorMessage } from "./messages";

type Outcome = { error?: string; notice?: string };

/**
 * Runs actions on jobs: keeps the outcome to show and refreshes the list
 * afterwards. The action may return a notice.
 */
export function useAction(refresh: () => Promise<void>) {
  const [outcome, setOutcome] = useState<Outcome>({});
  const run = useCallback(
    async (action: () => Promise<string | undefined>) => {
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
    },
    [refresh],
  );
  return { ...outcome, run };
}
